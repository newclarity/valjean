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
	ID      string `json:"id"`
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

// Want turns the config into a list, its rule and Single Redirects.
func (p *Provider) Want(cfg *services.Config) (want []services.Resource, err error) {
	if cfg.BulkRedirects != nil {
		if !reListName.MatchString(cfg.BulkRedirects.List) {
			err = NewErr(ErrInvalidListName, "key", "bulk_redirects.list", "value", cfg.BulkRedirects.List)
			goto end
		}
		want = append(want, wantList(cfg), wantListRule(cfg))
	}
	for _, w := range cfg.WildcardRedirects {
		want = append(want, wantSingle(cfg, w))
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

// connect reads the token and finds the domain's zone and account.
func (p *Provider) connect(ctx context.Context, domain string) (err error) {
	var creds credentials
	var query url.Values
	var zones []zone

	creds, err = loadCredentials(p.settingsDir)
	if err != nil {
		goto end
	}
	if p.api == nil {
		p.api = &client{http: p.http, token: creds.token, wait: p.busyWait}
	}
	query = url.Values{"name": {domain}}
	if creds.account != "" {
		query.Set("account.id", creds.account)
	}
	zones, err = getAll[zone](ctx, p.api, "/zones", query)
	if err != nil {
		goto end
	}
	switch len(zones) {
	case 0:
		err = NewErr(ErrNoZone, "domain", domain)
	case 1:
		p.zone = zones[0]
	default:
		err = NewErr(ErrManyZones, "domain", domain)
	}
end:
	return err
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
