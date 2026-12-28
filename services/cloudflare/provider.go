// Package cloudflare is the services provider for Cloudflare: Bulk Redirect
// lists, the rules that turn them on, and Single Redirects.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/newclarity/valjean/services"
)

// Name is what dns.provider calls this provider, and the name of its section
// in the config.
const Name = services.DefaultDNS

func init() {
	services.RegisterDNSProvider(Name, New)
}

// Settings is the config's cloudflare section.
type Settings struct {
	// Plan is the Cloudflare plan, which sets the limits: free, pro, business
	// or enterprise.
	Plan string `json:"plan"`
}

// limits per plan are from
// https://developers.cloudflare.com/rules/url-forwarding/#availability,
// as of December 2026. An Enterprise account may have agreed on more.
var limits = map[string][]services.Limit{
	"free":       planLimits(10, 5, 15, 10_000),
	"pro":        planLimits(25, 5, 15, 25_000),
	"business":   planLimits(50, 5, 15, 50_000),
	"enterprise": planLimits(300, 25, 50, 1_000_000),
}

func planLimits(singles, lists, listRules, redirects int) []services.Limit {
	return []services.Limit{
		{Name: "Single Redirects in the zone", Kind: services.WildcardRule, Max: singles},
		{Name: "Bulk Redirect lists in the account", Kind: services.RedirectList, Max: lists},
		{Name: "Bulk Redirect rules in the account", Kind: services.RedirectListRule, Max: listRules},
		{Name: "URL redirects across all lists in the account", Kind: services.RedirectList, Items: true, Max: redirects},
	}
}

var _ services.Provider = (*Provider)(nil)

// Provider reads and changes a site's redirects at Cloudflare.
type Provider struct {
	settings    Settings
	settingsDir string
	http        *http.Client
	api         API
	zone        zone
	// rulesets holds the ID of each phase's ruleset, "" when it has none yet.
	rulesets map[string]string
	// poll is the pause between looks at a list update, and busyWait the
	// first pause when Cloudflare is busy.
	poll     time.Duration
	busyWait time.Duration
}

// zone is a domain at Cloudflare.
type zone struct {
	ID string `json:"id"`
	// Name is the zone's domain, which a site on a subdomain doesn't share.
	Name    string `json:"-"`
	Account struct {
		ID string `json:"id"`
	} `json:"account"`
}

// New makes the provider. It reads the token only when first needed.
func New(args services.ProviderArgs) (_ services.Provider, err error) {
	var p *Provider
	var dec *json.Decoder
	var ok bool

	p = &Provider{
		settings:    Settings{Plan: "free"},
		settingsDir: args.SettingsDir,
		http:        args.HTTPClient,
		poll:        2 * time.Second,
		busyWait:    2 * time.Second,
	}
	if p.http == nil {
		p.http = &http.Client{Timeout: 2 * time.Minute}
	}
	if args.Settings != nil {
		dec = json.NewDecoder(bytes.NewReader(args.Settings))
		dec.DisallowUnknownFields()
		err = dec.Decode(&p.settings)
		if err != nil {
			err = NewErr(ErrInvalidSettings, err)
			goto end
		}
	}
	_, ok = limits[p.settings.Plan]
	if !ok {
		err = NewErr(ErrInvalidSettings, "key", "cloudflare.plan", "value", p.settings.Plan, "reason", "want free, pro, business or enterprise")
	}
end:
	return p, err
}

// Capabilities says what the provider can do on the site's plan.
func (p *Provider) Capabilities() services.Capabilities {
	return services.Capabilities{
		Kinds:  []services.Kind{services.RedirectList, services.RedirectListRule, services.WildcardRule},
		Limits: limits[p.settings.Plan],
	}
}

var reListName = regexp.MustCompile(`^[A-Za-z0-9_]{1,50}$`)

// Want turns the config into a list, its rule and Single Redirects. A zone's
// Single Redirects run for all its hosts, so those of a site on a subdomain are
// limited to its own.
func (p *Provider) Want(cfg *services.Config) (want []services.Resource, err error) {
	var host string

	if p.zone.Name == "" {
		err = NewErr(ErrNotRead)
		goto end
	}
	if cfg.BulkRedirects != nil {
		if !reListName.MatchString(cfg.BulkRedirects.List) {
			err = NewErr(ErrInvalidListName, "key", "bulk_redirects.list", "value", cfg.BulkRedirects.List)
			goto end
		}
		want = append(want, wantList(cfg), wantListRule(cfg))
	}
	if cfg.Domain != p.zone.Name {
		host = cfg.Domain
	}
	for _, w := range cfg.WildcardRedirects {
		want = append(want, wantSingle(cfg, w, host))
	}
end:
	return want, err
}

// Live reads the account's redirect lists and list rules when the config has
// a list, and the zone's Single Redirects when it has wildcard redirects.
func (p *Provider) Live(ctx context.Context, cfg *services.Config) (live []services.Resource, err error) {
	var more []services.Resource

	err = p.connect(ctx, cfg.Domain)
	if err != nil {
		goto end
	}
	p.rulesets = map[string]string{}
	if cfg.BulkRedirects != nil {
		live, err = p.liveLists(ctx, cfg.BulkRedirects.List)
		if err != nil {
			goto end
		}
		more, err = p.liveRules(ctx, services.RedirectListRule)
		if err != nil {
			goto end
		}
		live = append(live, more...)
	}
	if len(cfg.WildcardRedirects)+len(cfg.RemoveRedirects) > 0 {
		more, err = p.liveRules(ctx, services.WildcardRule)
		live = append(live, more...)
	}
end:
	return live, err
}

// connect reads the token and finds the domain's zone and account. The zone
// of a site on a subdomain is usually that of a domain above it.
func (p *Provider) connect(ctx context.Context, domain string) (err error) {
	var creds credentials

	creds, err = loadCredentials(p.settingsDir)
	if err != nil {
		goto end
	}
	if p.api == nil {
		p.api = &client{http: p.http, token: creds.token, wait: p.busyWait}
	}
	for name := domain; strings.Contains(name, "."); _, name, _ = strings.Cut(name, ".") {
		p.zone, err = p.findZone(ctx, name, creds.account)
		if err != nil || p.zone.ID != "" {
			goto end
		}
	}
	err = NewErr(ErrNoZone, "domain", domain)
end:
	return err
}

// findZone returns the zone with a name, or an empty one when there is none.
func (p *Provider) findZone(ctx context.Context, name, account string) (z zone, err error) {
	var query url.Values
	var zones []zone

	query = url.Values{"name": {name}}
	if account != "" {
		query.Set("account.id", account)
	}
	zones, err = getAll[zone](ctx, p.api, "/zones", query)
	if err != nil {
		goto end
	}
	switch len(zones) {
	case 0:
	case 1:
		z = zones[0]
		z.Name = name
	default:
		err = NewErr(ErrManyZones, "domain", name)
	}
end:
	return z, err
}

// Apply makes one change.
func (p *Provider) Apply(ctx context.Context, change services.Change) (err error) {
	if p.rulesets == nil {
		err = NewErr(ErrNotRead)
		goto end
	}
	if change.Want.Kind == services.RedirectList {
		err = p.applyList(ctx, change)
		goto end
	}
	err = p.applyRule(ctx, change)
end:
	return err
}
