package cloudflare

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/newclarity/valjean/providers"
	"github.com/newclarity/valjean/services"
	"github.com/newclarity/valjean/services/cloudflare/cloudflaretest"
	"github.com/newclarity/valjean/services/dns"
	"github.com/newclarity/valjean/services/dns/dnstest"
)

// dnsConfig has a record of every type.
func dnsConfig(t *testing.T) *services.Config {
	t.Helper()
	catalog, err := providers.BuiltIn()
	if err != nil {
		t.Fatal(err)
	}
	priority := 20
	cfg, err := services.Setup(services.SetupArgs{
		Hosts:   []string{"example.com"},
		Catalog: catalog,
		Sections: map[string]*dns.Section{"example.com": {
			Website: &dns.Website{Host: "github-pages", Account: "example"},
			Email:   &dns.Email{Provider: "google-workspace"},
			Records: []dns.Record{
				{Name: "shop", Type: "CNAME", Value: "shops.example.net"},
				{Name: "@", Type: "CAA", Value: `0 issue "letsencrypt.org"`},
				{Name: "_sip._tcp", Type: "SRV", Value: "10 5 5060 sip.example.net"},
				{Name: "long._domainkey", Type: "TXT", Value: `v=DKIM1; p="` + strings.Repeat(`a\`, 200)},
				{Name: "lists", Type: "MX", Value: "mx.example.net", Priority: &priority},
				{Name: "sub", Type: "NS", Value: "ns.example.net"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestAddDomainWithRecords(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	s.Zones = 0
	cfg := dnsConfig(t)
	cfg.BulkRedirects = testConfig().BulkRedirects
	cfg.WildcardRedirects = testConfig().WildcardRedirects
	plan, p := makePlan(t, s, cfg)
	if changes(plan)[0] != "add domain example.com" || changes(plan)[1] != "add DNS record example.com A 185.199.108.153, proxied (website)" {
		t.Errorf("plan = %q", changes(plan))
	}
	if len(s.Writes()) != 0 {
		t.Errorf("planning wrote: %q", s.Writes())
	}
	err := plan.Apply(t.Context(), p, func(services.Change) {})
	if err != nil {
		t.Fatal(err)
	}
	status := p.Status()["example.com"]
	if status.Active || !slices.Equal(status.Nameservers, cloudflaretest.Nameservers) {
		t.Errorf("status = %+v", status)
	}
	plan, _ = makePlan(t, s, cfg)
	if len(plan.Changes) != 0 {
		t.Errorf("planning again gives %q", changes(plan))
	}

	c := dnstest.New(t, s.ZoneFile).Client()
	err = c.Confirm(t.Context(), status.Nameservers, cfg.Zones[0])
	if err != nil {
		t.Errorf("Confirm() = %v", err)
	}
	s.RemoveRecords("SRV")
	err = c.Confirm(t.Context(), status.Nameservers, cfg.Zones[0])
	if !errors.Is(err, dns.ErrNotConfirmed) || !strings.Contains(err.Error(), "_sip._tcp") {
		t.Errorf("Confirm() without the SRV record = %v", err)
	}
}

func TestRecordsOfOthersStay(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	record := func(id, name, kind, content string) object {
		return object{"id": id, "name": name, "type": kind, "content": content, "proxied": false, "ttl": 300}
	}
	mx := record("5", "example.com", "MX", "mx.old.example")
	mx["priority"] = 10
	s.Records = []object{
		record("1", "example.com", "A", "192.0.2.10"),
		record("2", "www.example.com", "A", "192.0.2.10"),
		record("3", "blog.example.com", "A", "192.0.2.20"),
		record("4", "example.com", "TXT", `"google-site-verification=x"`),
		mx,
		record("6", "example.com", "TXT", `v=spf1 include:_spf.google.com ~all`), // Without quotes, as older ones are.
		record("7", "example.com", "HTTPS", "1 . alpn=h3"),
		record("8", "shop.example.com", "CNAME", "shops.example.net"),
	}
	cfg := dnsConfig(t)
	plan, _ := makePlan(t, s, cfg)
	got := changes(plan)[:4]
	want := []string{
		"remove DNS record www.example.com A 192.0.2.10",
		"update DNS record example.com A 185.199.108.153, proxied (website)",
		"update DNS record example.com MX 1 smtp.google.com (email)",
		"add DNS record example.com A 185.199.109.153, proxied (website)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("plan = %q, want it to start %q", changes(plan), want)
	}
	if len(plan.Alone) != 2 || plan.Alone[0].Key != "blog.example.com A" || plan.Alone[1].Record.Value != "google-site-verification=x" {
		t.Errorf("left alone = %+v", plan.Alone)
	}
	apply(t, s, cfg)
	for _, id := range []string{"3", "4", "6", "7", "8"} {
		if !slices.ContainsFunc(s.Records, func(r object) bool { return r["id"] == id }) {
			t.Errorf("record %s is gone", id)
		}
	}
}

func TestAddDomainProblems(t *testing.T) {
	for _, tt := range []struct {
		name  string
		setup func(*cloudflaretest.Server)
		want  error
		names string
	}{
		{"two accounts", func(s *cloudflaretest.Server) { s.Accounts = 2 }, ErrWhichAccount, "accounts=2"},
		{"no account to see", func(s *cloudflaretest.Server) { s.Forbidden = []string{"/accounts"} }, ErrWhichAccount, accountVar},
		{"no right to read records", func(s *cloudflaretest.Server) {
			s.Zones = 1
			s.Forbidden = []string{"/zones/zone-1/dns_records"}
		}, ErrUnauthorized, dnsEdit},
	} {
		s := cloudflaretest.New(t, "example.com")
		s.Zones = 0
		tt.setup(s)
		_, err := services.MakePlan(t.Context(), dnsConfig(t), newProvider(t, s))
		if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.names) {
			t.Errorf("%s: err = %v, want %v naming %s", tt.name, err, tt.want, tt.names)
		}
	}
	s := cloudflaretest.New(t, "example.com")
	s.Zones, s.Accounts = 0, 2
	p := newProvider(t, s)
	t.Setenv(accountVar, cloudflaretest.Account)
	_, err := services.MakePlan(t.Context(), dnsConfig(t), p)
	if err != nil {
		t.Errorf("with %s set: %v", accountVar, err)
	}
}

func TestPermissions(t *testing.T) {
	list := func(p *Provider, cfg *services.Config) (names []string) {
		for _, need := range p.Permissions(cfg) {
			names = append(names, need.Name)
		}
		return names
	}
	s := cloudflaretest.New(t, "example.com")
	p := newProvider(t, s)
	if got := list(p, dnsConfig(t)); !slices.Equal(got, []string{zoneEdit, dnsEdit}) {
		t.Errorf("before anything is known: %q", got)
	}
	_, p = makePlan(t, s, dnsConfig(t))
	if got := list(p, dnsConfig(t)); !slices.Equal(got, []string{zoneRead, dnsEdit}) {
		t.Errorf("for a domain that is there: %q", got)
	}
	if got := list(p, testConfig()); !slices.Equal(got, []string{zoneRead, singlesEdit, listsEdit, bulkEdit}) {
		t.Errorf("for redirects: %q", got)
	}
}
