package services

import (
	"slices"
	"strconv"

	"github.com/newclarity/valjean/services/dns"
)

// The settings of a DNS record that are compared.
const (
	fieldValue   = "value"
	fieldProxied = "proxied"
)

// NewDNSRecord describes a record of a domain, wanted or live.
func NewDNSRecord(domain string, r dns.Record) Resource {
	return Resource{
		Kind:   DNSRecord,
		Key:    r.FullName(domain) + " " + r.Type,
		Host:   domain,
		Record: r,
		Fields: map[string]string{
			fieldValue:   r.Content(),
			fieldProxied: strconv.FormatBool(r.Proxied),
		},
	}
}

// compareDNS plans how to get a domain's records as the site file has them.
// Removals come first, because a name can't get a CNAME while it still has an
// address. A live record goes only when it does the job of one in the file;
// the others stay.
func (p *Plan) compareDNS(setup *dns.Setup, live []Resource) {
	var there, extra, want []Resource
	var updates, adds []Change
	var at int

	if !slices.ContainsFunc(live, func(r Resource) bool { return r.Kind == Domain && r.Key == setup.Domain }) {
		p.Changes = append(p.Changes, Change{Action: Add, Want: Resource{Kind: Domain, Key: setup.Domain}})
	}
	for _, r := range live {
		if r.Kind == DNSRecord && r.Host == setup.Domain {
			there = append(there, r)
		}
	}
	for _, w := range setup.Wants {
		r := NewDNSRecord(setup.Domain, w.Record)
		r.Description = w.Purpose
		at = slices.IndexFunc(there, func(l Resource) bool { return l.Record.Same(w.Record) })
		if at < 0 {
			want = append(want, r)
			continue
		}
		if there[at].Record.Proxied != w.Proxied {
			updates = append(updates, updateRecord(r, there[at]))
		}
		there = slices.Delete(there, at, at+1)
	}
	for _, l := range there {
		if setup.Replaces(l.Record) {
			extra = append(extra, l)
			continue
		}
		p.Alone = append(p.Alone, l)
	}
	for _, w := range want {
		at = slices.IndexFunc(extra, func(l Resource) bool { return l.Key == w.Key })
		if at < 0 {
			adds = append(adds, Change{Action: Add, Want: w, Fields: diff(w.Fields, nil, true)})
			continue
		}
		updates = append(updates, updateRecord(w, extra[at]))
		extra = slices.Delete(extra, at, at+1)
	}
	for _, l := range extra {
		p.Changes = append(p.Changes, Change{Action: Remove, Live: l, Fields: diff(nil, l.Fields, true)})
	}
	p.Changes = append(append(p.Changes, updates...), adds...)
}

func updateRecord(want, live Resource) Change {
	return Change{Action: Update, Want: want, Live: live, Fields: diff(want.Fields, live.Fields, false)}
}
