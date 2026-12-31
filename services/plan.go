package services

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/newclarity/valjean/services/dns"
)

// Kind is a kind of resource a provider manages.
type Kind string

const (
	// RedirectList holds exact redirects.
	RedirectList Kind = "redirect list"
	// RedirectListRule turns a redirect list on, at providers that need one.
	RedirectListRule Kind = "redirect list rule"
	// WildcardRule is one wildcard redirect.
	WildcardRule Kind = "wildcard redirect"
	// Domain is a domain at the provider.
	Domain Kind = "domain"
	// DNSRecord is one record of a domain.
	DNSRecord Kind = "DNS record"
)

// Resource is one thing at a provider, wanted or live, as plain data.
type Resource struct {
	Kind Kind
	// Key identifies the resource among others of its kind: a list's name or
	// a rule's ref.
	Key         string
	Description string
	// Host is the one host a rule is for. It is "" for a rule that is for every
	// host of the domain, and for a list.
	Host string
	// Fields holds the settings to compare. A wanted resource names only the
	// ones the config sets, so a live one may have more.
	Fields map[string]string
	// Items holds a list's old URLs and what each does. It is nil for a live
	// list the config doesn't name; Count has the number.
	Items map[string]string
	Count int
	// ID is the provider's own ID for a live resource.
	ID string
	// Record is the record of a DNSRecord, whose domain is Host.
	Record dns.Record
}

// count is how many items the resource holds.
func (r Resource) count() (n int) {
	n = r.Count
	if r.Items != nil {
		n = len(r.Items)
	}
	return n
}

// Action is what a change does.
type Action string

const (
	Add    Action = "add"
	Update Action = "update"
	Remove Action = "remove"
)

// Change is one step of a plan.
type Change struct {
	Action Action
	// Want is empty for a removal.
	Want Resource
	// Live is empty for an addition.
	Live Resource
	// Fields and Items say what differs.
	Fields []Diff
	Items  []Diff
}

// Diff is one difference. Live is empty for something new, and Want for
// something that goes away.
type Diff struct {
	Name string
	Live string
	Want string
}

// String describes the difference on one line.
func (d Diff) String() (s string) {
	switch {
	case d.Live == "":
		s = "+ " + d.Name + " -> " + d.Want
	case d.Want == "":
		s = "- " + d.Name + " -> " + d.Live
	default:
		s = "~ " + d.Name + " -> " + d.Want + " (live: " + d.Live + ")"
	}
	return s
}

// String describes the change on one line.
func (c Change) String() (s string) {
	var r Resource
	var added, changed, removed int

	r = c.Want
	if c.Action == Remove {
		r = c.Live
	}
	s = string(c.Action) + " " + string(r.Kind) + " " + r.Key
	if r.Kind == DNSRecord {
		s += " " + r.Fields[fieldValue]
	}
	if r.Kind == DNSRecord && r.Record.Proxied {
		s += ", proxied"
	}
	if r.Description != "" {
		s += " (" + r.Description + ")"
	}
	if len(c.Items) == 0 {
		goto end
	}
	for _, d := range c.Items {
		switch {
		case d.Live == "":
			added++
		case d.Want == "":
			removed++
		default:
			changed++
		}
	}
	s += fmt.Sprintf(": %d new, %d changed, %d removed", added, changed, removed)
end:
	return s
}

// Plan is what to change so that what is live matches the config.
type Plan struct {
	// Changes are in the order to make them.
	Changes []Change
	// Alone are the live DNS records that the site file doesn't have and that
	// stay as they are.
	Alone []Resource
}

// MakePlan compares the config with what is live. It changes nothing.
func MakePlan(ctx context.Context, cfg *Config, p Provider) (plan *Plan, err error) {
	var caps Capabilities
	var want, live []Resource

	caps = p.Capabilities()
	err = supports(caps, cfg)
	if err != nil {
		goto end
	}
	live, err = p.Live(ctx, cfg)
	if err != nil {
		goto end
	}
	want, err = p.Want(cfg)
	if err != nil {
		goto end
	}
	plan = &Plan{}
	for _, setup := range cfg.Zones {
		plan.compareDNS(setup, live)
	}
	plan.remove(cfg.RemoveRedirects, live)
	err = plan.compare(want, live, cfg.RemoveRedirects)
	if err != nil {
		goto end
	}
	err = plan.checkLimits(caps.Limits, live)
end:
	return plan, err
}

// supports fails for each thing the config asks for that the provider can't do.
func supports(caps Capabilities, cfg *Config) error {
	var errs []error

	if cfg.BulkRedirects != nil && !slices.Contains(caps.Kinds, RedirectList) {
		errs = append(errs, NewErr(ErrUnsupported, "provider", cfg.DNS.Provider, "key", "bulk_redirects"))
	}
	if len(cfg.WildcardRedirects)+len(cfg.RemoveRedirects) > 0 && !slices.Contains(caps.Kinds, WildcardRule) {
		errs = append(errs, NewErr(ErrUnsupported, "provider", cfg.DNS.Provider, "key", "wildcard_redirects"))
	}
	if len(cfg.Zones) > 0 && !slices.Contains(caps.Kinds, DNSRecord) {
		errs = append(errs, NewErr(ErrUnsupported, "provider", cfg.DNS.Provider, "key", "dns"))
	}
	return CombineErrs(errs)
}

// remove plans the removals the config asks for. They come first, to make
// room under the provider's limits.
func (p *Plan) remove(refs []string, live []Resource) {
	for _, r := range live {
		if r.Kind == WildcardRule && slices.Contains(refs, r.Key) {
			p.Changes = append(p.Changes, Change{Action: Remove, Live: r})
		}
	}
}

// compare plans an addition or update for each wanted resource that isn't
// live as it should be. Live resources the config doesn't name are left out.
func (p *Plan) compare(want, live []Resource, removed []string) error {
	var errs []error
	var at int
	var c Change

	for _, w := range want {
		at = slices.IndexFunc(live, func(l Resource) bool { return l.Kind == w.Kind && l.Key == w.Key })
		if at >= 0 && w.Host != live[at].Host {
			errs = append(errs, NewErr(ErrOtherSite, "ref", w.Key, "live_rule", live[at].Description))
			continue
		}
		if at >= 0 {
			c = Change{
				Action: Update,
				Want:   w,
				Live:   live[at],
				Fields: diff(w.Fields, live[at].Fields, false),
				Items:  diff(w.Items, live[at].Items, true),
			}
			if len(c.Fields)+len(c.Items) > 0 {
				p.Changes = append(p.Changes, c)
			}
			continue
		}
		at = slices.IndexFunc(live, func(l Resource) bool {
			return twin(w, l) && !named(want, l) && (l.Kind != WildcardRule || !slices.Contains(removed, l.Key))
		})
		if at >= 0 {
			errs = append(errs, NewErr(ErrOtherRef, "rule", w.Description, "config_ref", w.Key, "live_ref", live[at].Key))
			continue
		}
		p.Changes = append(p.Changes, Change{Action: Add, Want: w, Items: diff(w.Items, nil, true)})
	}
	return CombineErrs(errs)
}

// twin reports whether a live rule is the wanted one under another ref, as
// when it was made by hand. Adding the wanted one would then make a duplicate.
func twin(want, live Resource) bool {
	return want.Kind == live.Kind && want.Kind != RedirectList && want.Host == live.Host &&
		(want.Description != "" && want.Description == live.Description || len(diff(want.Fields, live.Fields, false)) == 0)
}

// named reports whether the config names a live resource.
func named(want []Resource, live Resource) bool {
	return slices.ContainsFunc(want, func(w Resource) bool { return w.Kind == live.Kind && w.Key == live.Key })
}

// diff compares two maps, in order of name. What only live has counts as a
// difference when all is true.
func diff(want, live map[string]string, all bool) (diffs []Diff) {
	var have string
	var ok bool

	for name, value := range want {
		have, ok = live[name]
		if !ok || have != value {
			diffs = append(diffs, Diff{Name: name, Live: have, Want: value})
		}
	}
	for name, value := range live {
		_, ok = want[name]
		if all && !ok {
			diffs = append(diffs, Diff{Name: name, Live: value})
		}
	}
	slices.SortFunc(diffs, func(a, b Diff) int { return strings.Compare(a.Name, b.Name) })
	return diffs
}

// checkLimits fails when the plan would take more of something than the
// provider allows, counting what the config doesn't name too.
func (p *Plan) checkLimits(limits []Limit, live []Resource) error {
	var errs []error
	var before, after int

	for _, l := range limits {
		before = 0
		for _, r := range live {
			before += l.uses(r)
		}
		after = before
		for _, c := range p.Changes {
			after += l.uses(c.Want) - l.uses(c.Live)
		}
		if after > l.Max && after > before {
			errs = append(errs, NewErr(ErrPassesLimit, "limit", l.Name, "max", l.Max, "live", before, "planned", after))
		}
	}
	return CombineErrs(errs)
}

// uses is how much of a limit a resource takes up.
func (l Limit) uses(r Resource) (n int) {
	switch {
	case r.Kind != l.Kind:
	case l.Items:
		n = r.count()
	default:
		n = 1
	}
	return n
}

// Apply makes the plan's changes in order, calling done after each. It stops
// at the first that fails; planning again then gives what is left.
func (p *Plan) Apply(ctx context.Context, provider Provider, done func(Change)) (err error) {
	for _, c := range p.Changes {
		err = provider.Apply(ctx, c)
		if err != nil {
			err = NewErr(ErrApplying, "change", c.String(), err)
			goto end
		}
		done(c)
	}
end:
	return err
}
