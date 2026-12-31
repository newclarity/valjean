// Package cloudflare is the services provider for Cloudflare: domains and
// their DNS records, Bulk Redirect lists, the rules that turn them on, and
// Single Redirects.
package cloudflare

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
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

// Provider reads and changes a site's DNS and redirects at Cloudflare.
type Provider struct {
	settings  Settings
	configDir string
	http      *http.Client
	api       API
	// account is the one CLOUDFLARE_ACCOUNT_ID names, or "".
	account string
	// zone is where the site's redirects are. Its ID is "" until the plan has
	// added the domain.
	zone *zone
	// zones holds every domain read or added, by name.
	zones map[string]*zone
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
	Name        string   `json:"-"`
	Status      string   `json:"status"`
	NameServers []string `json:"name_servers"`
	Account     account  `json:"account"`
}

type account struct {
	ID string `json:"id"`
}

// New makes the provider. It reads the token only when first needed.
func New(args services.ProviderArgs) (_ services.Provider, err error) {
	var p *Provider
	var dec *json.Decoder
	var ok bool

	p = &Provider{
		settings:  Settings{Plan: "free"},
		configDir: args.ConfigDir,
		http:      args.HTTPClient,
		poll:      2 * time.Second,
		busyWait:  2 * time.Second,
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
		Kinds:  []services.Kind{services.Domain, services.DNSRecord, services.RedirectList, services.RedirectListRule, services.WildcardRule},
		Limits: limits[p.settings.Plan],
	}
}

var reListName = regexp.MustCompile(`^[A-Za-z0-9_]{1,50}$`)

// Want turns the config into a list, its rule and Single Redirects. A zone's
// Single Redirects run for all its hosts, so those of a site on a subdomain are
// limited to its own.
func (p *Provider) Want(cfg *services.Config) (want []services.Resource, err error) {
	var host string

	if !cfg.HasRedirects() {
		goto end
	}
	if p.zone == nil {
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

// Live reads the records of each domain in the config, the account's redirect
// lists and list rules when the config has a list, and the zone's Single
// Redirects when it has wildcard redirects.
func (p *Provider) Live(ctx context.Context, cfg *services.Config) (live []services.Resource, err error) {
	var more []services.Resource

	err = p.connect(ctx, cfg)
	if err != nil {
		goto end
	}
	p.rulesets = map[string]string{}
	for _, setup := range cfg.Zones {
		if p.zones[setup.Domain].ID == "" {
			continue
		}
		live = append(live, services.Resource{Kind: services.Domain, Key: setup.Domain, ID: p.zones[setup.Domain].ID})
		more, err = p.liveRecords(ctx, p.zones[setup.Domain])
		if err != nil {
			goto end
		}
		live = append(live, more...)
	}
	if cfg.BulkRedirects != nil {
		more, err = p.liveLists(ctx, cfg.BulkRedirects.List)
		if err != nil {
			goto end
		}
		live = append(live, more...)
		more, err = p.liveRules(ctx, services.RedirectListRule)
		if err != nil {
			goto end
		}
		live = append(live, more...)
	}
	if len(cfg.WildcardRedirects)+len(cfg.RemoveRedirects) > 0 && p.zone.ID != "" {
		more, err = p.liveRules(ctx, services.WildcardRule)
		live = append(live, more...)
	}
end:
	return live, err
}

// connect reads the token and finds the zone of each domain in the config. A
// domain in its dns: part may be missing, and then the plan adds it.
func (p *Provider) connect(ctx context.Context, cfg *services.Config) (err error) {
	var creds credentials
	var z zone

	creds, err = loadCredentials(p.configDir)
	if err != nil {
		goto end
	}
	p.account = creds.account
	if p.api == nil {
		p.api = &client{http: p.http, token: creds.token, wait: p.busyWait}
	}
	p.zones = map[string]*zone{}
	p.zone = nil
	for _, setup := range cfg.Zones {
		z, err = p.findZone(ctx, setup.Domain)
		if err != nil {
			goto end
		}
		if z.ID == "" {
			z.Account.ID, err = p.findAccount(ctx)
		}
		if err != nil {
			goto end
		}
		p.zones[setup.Domain] = new(z)
	}
	if cfg.HasRedirects() {
		err = p.connectRedirects(ctx, cfg.Domain)
	}
end:
	return err
}

// connectRedirects finds the zone for the site's redirects. That of a site on
// a subdomain is usually a domain above it.
func (p *Provider) connectRedirects(ctx context.Context, domain string) (err error) {
	var z zone

	for name := domain; strings.Contains(name, "."); _, name, _ = strings.Cut(name, ".") {
		p.zone = p.zones[name]
		if p.zone != nil {
			goto end
		}
		z, err = p.findZone(ctx, name)
		if err != nil {
			goto end
		}
		if z.ID != "" {
			p.zone = new(z)
			p.zones[name] = p.zone
			goto end
		}
	}
	err = NewErr(ErrNoZone, "domain", domain)
end:
	return err
}

// findAccount finds the account to add a domain to.
func (p *Provider) findAccount(ctx context.Context) (id string, err error) {
	var accounts []account
	var zones []zone

	id = p.account
	if id != "" {
		goto end
	}
	accounts, err = getAll[account](ctx, p.api, "/accounts", url.Values{})
	if err != nil && !errors.Is(err, ErrUnauthorized) {
		goto end
	}
	if len(accounts) == 0 {
		// The token may not list accounts, but the domains it sees name theirs.
		zones, err = getAll[zone](ctx, p.api, "/zones", url.Values{"per_page": {"50"}})
		if err != nil {
			goto end
		}
		for _, z := range zones {
			if !slices.Contains(accounts, z.Account) {
				accounts = append(accounts, z.Account)
			}
		}
	}
	if len(accounts) != 1 {
		err = NewErr(ErrWhichAccount, "accounts", len(accounts))
		goto end
	}
	id = accounts[0].ID
end:
	return id, err
}

// findZone returns the zone with a name, or an empty one when there is none.
func (p *Provider) findZone(ctx context.Context, name string) (z zone, err error) {
	var query url.Values
	var zones []zone

	z.Name = name
	query = url.Values{"name": {name}}
	if p.account != "" {
		query.Set("account.id", p.account)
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
	switch cmp.Or(change.Want.Kind, change.Live.Kind) {
	case services.Domain:
		err = p.addZone(ctx, change.Want.Key)
	case services.DNSRecord:
		err = p.applyRecord(ctx, change)
	case services.RedirectList:
		err = p.applyList(ctx, change)
	default:
		err = p.applyRule(ctx, change)
	}
end:
	return err
}

// addZone adds a domain to the account, without any records.
func (p *Provider) addZone(ctx context.Context, name string) (err error) {
	var in struct {
		Name    string  `json:"name"`
		Type    string  `json:"type"`
		Account account `json:"account"`
	}
	var z *zone

	z = p.zones[name]
	in.Name = name
	in.Type = "full"
	in.Account = z.Account
	_, err = p.api.Call(ctx, http.MethodPost, "/zones", in, z)
	return err
}

// Status says which nameservers each domain has at Cloudflare, and whether it
// uses them.
func (p *Provider) Status() map[string]services.DomainStatus {
	var status map[string]services.DomainStatus

	status = map[string]services.DomainStatus{}
	for name, z := range p.zones {
		if z.ID != "" {
			status[name] = services.DomainStatus{Nameservers: z.NameServers, Active: z.Status == "active"}
		}
	}
	return status
}

// Permissions lists what a token needs for the config.
func (p *Provider) Permissions(cfg *services.Config) (list []services.Permission) {
	var missing bool

	for _, setup := range cfg.Zones {
		missing = missing || p.zones[setup.Domain] == nil || p.zones[setup.Domain].ID == ""
	}
	if missing {
		list = append(list, services.Permission{Name: zoneEdit, For: "adding the domain; Read is enough once it's at Cloudflare"})
	}
	if !missing {
		list = append(list, services.Permission{Name: zoneRead, For: "finding the domain"})
	}
	if len(cfg.Zones) > 0 {
		list = append(list, services.Permission{Name: dnsEdit, For: "creating the records"})
	}
	if len(cfg.WildcardRedirects)+len(cfg.RemoveRedirects) > 0 {
		list = append(list, services.Permission{Name: singlesEdit, For: "wildcard redirects"})
	}
	if cfg.BulkRedirects != nil {
		list = append(list,
			services.Permission{Name: listsEdit, For: "bulk redirects"},
			services.Permission{Name: bulkEdit, For: "bulk redirects"},
		)
	}
	return list
}
