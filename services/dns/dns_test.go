package dns_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/newclarity/valjean/providers"
	"github.com/newclarity/valjean/services/dns"
	"github.com/newclarity/valjean/services/dns/dnstest"
	"gopkg.in/yaml.v3"
)

const domain = "example.com"

func catalog(t *testing.T) *dns.Catalog {
	t.Helper()
	c, err := providers.BuiltIn()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func section(t *testing.T, text string) *dns.Section {
	t.Helper()
	s := &dns.Section{}
	dec := yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	err := dec.Decode(s)
	if err != nil {
		t.Fatalf("%v in:\n%s", err, text)
	}
	return s
}

func lines(setup *dns.Setup) (out []string) {
	for _, w := range setup.Wants {
		line := w.Name + " " + w.Type + " " + w.Content()
		if w.Proxied {
			line += " proxied"
		}
		out = append(out, line)
	}
	return out
}

// The example in the design and the README.
const example = `
website: {host: github-pages, account: Example}
email: {provider: google-workspace}
records:
  - {name: shop, type: CNAME, value: Shops.example.net.}
`

func TestSetup(t *testing.T) {
	setup, report := section(t, example).Setup(domain, catalog(t))
	if len(report.Mistakes) != 0 {
		t.Fatalf("mistakes: %v", report.Mistakes)
	}
	want := []string{
		"@ A 185.199.108.153 proxied", "@ A 185.199.109.153 proxied", "@ A 185.199.110.153 proxied", "@ A 185.199.111.153 proxied",
		"@ AAAA 2606:50c0:8000::153 proxied", "@ AAAA 2606:50c0:8001::153 proxied", "@ AAAA 2606:50c0:8002::153 proxied", "@ AAAA 2606:50c0:8003::153 proxied",
		"www CNAME example.github.io proxied",
		"shop CNAME shops.example.net",
		"@ MX 1 smtp.google.com", "@ TXT v=spf1 include:_spf.google.com ~all",
	}
	if !slices.Equal(lines(setup), want) {
		t.Errorf("records:\n%s\nwant:\n%s", strings.Join(lines(setup), "\n"), strings.Join(want, "\n"))
	}
	setup, _ = section(t, "website: {host: github-pages, account: x, proxied: false}").Setup(domain, catalog(t))
	if setup.Wants[0].Proxied {
		t.Error("proxied: false still gives proxied records")
	}
	setup, _ = section(t, "email: {provider: none}").Setup(domain, catalog(t))
	if !slices.Equal(lines(setup), []string{"@ TXT v=spf1 -all", "_dmarc TXT v=DMARC1; p=reject"}) {
		t.Errorf("no email: %q", lines(setup))
	}
	// The user's own SPF record replaces the provider's, since only one works.
	setup, report = section(t, `
email: {provider: google-workspace}
records: [{name: "@", type: TXT, value: "v=spf1 include:mail.example.net ~all"}]`).Setup(domain, catalog(t))
	if !slices.Equal(lines(setup), []string{"@ TXT v=spf1 include:mail.example.net ~all", "@ MX 1 smtp.google.com"}) {
		t.Errorf("own SPF: %q", lines(setup))
	}
	if len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0].Text, "include:_spf.google.com") {
		t.Errorf("warnings = %v, want one that names what the SPF record lacks", report.Warnings)
	}
}

func TestMistakes(t *testing.T) {
	for _, tt := range []struct{ name, text, want string }{
		{"unknown host", "website: {host: netlify}", "github-pages"},
		{"no account", "website: {host: github-pages}", "needs account:"},
		{"account that is a host", "website: {host: github-pages, account: evil.example}", "needs account:"},
		{"unknown provider", "email: {provider: pigeon}", "google-workspace, microsoft-365, none"},
		{"domain in a name", "records: [{name: shop.example.com, type: A, value: 192.0.2.1}]", `use "shop"`},
		{"bad address", "records: [{name: a, type: A, value: 192.0.2.300}]", "IPv4"},
		{"IPv6 in an A", `records: [{name: a, type: A, value: "2001:db8::1"}]`, "IPv4"},
		{"address in a CNAME", "records: [{name: a, type: CNAME, value: 192.0.2.1}]", "full host name"},
		{"short CNAME", "records: [{name: a, type: CNAME, value: www}]", "full host name"},
		{"CNAME to itself", "records: [{name: a, type: CNAME, value: a.example.com}]", "itself"},
		{"unknown type", "records: [{name: a, type: ALIAS, value: b.example.net}]", "one of A, AAAA"},
		{"MX without a priority", "records: [{name: a, type: MX, value: b.example.net}]", "priority"},
		{"MX to an address", "records: [{name: a, type: MX, value: 192.0.2.1, priority: 1}]", "mail server's full host name"},
		{"priority elsewhere", "records: [{name: a, type: A, value: 192.0.2.1, priority: 1}]", "only an MX"},
		{"proxied text", "records: [{name: a, type: TXT, value: x, proxied: true}]", "proxied"},
		{"bad SRV", "records: [{name: _sip._tcp, type: SRV, value: 1 2 sip.example.com}]", "a port"},
		{"nameservers", `records: [{name: "@", type: NS, value: ns.example.net}]`, "registrar"},
		{"CNAME with company", "records: [{name: a, type: CNAME, value: b.example.net}, {name: a, type: TXT, value: x}]", "a name with a CNAME"},
		{"two CNAMEs", "records: [{name: a, type: CNAME, value: b.example.net}, {name: a, type: CNAME, value: c.example.net}]", "two CNAME"},
		{"twice", "records: [{name: a, type: A, value: 192.0.2.1}, {name: A, type: a, value: 192.0.2.1}]", "twice"},
		{"two SPF", "records: [{name: '@', type: TXT, value: v=spf1 -all}, {name: '@', type: TXT, value: v=spf1 ~all}]", "two SPF"},
		{"website twice", "website: {host: github-pages, account: x}\nrecords: [{name: www, type: A, value: 192.0.2.1}]", "take www out"},
		{"email at the new host", "website: {host: github-pages, account: x}\nrecords: [{name: '@', type: MX, value: example.com, priority: 0}]", "new web host"},
		{"email at www", "website: {host: github-pages, account: x}\nrecords: [{name: mail, type: CNAME, value: www.example.com}, {name: '@', type: MX, value: mail.example.com, priority: 0}]", "new web host"},
		{"mail server without an address", "records: [{name: '@', type: MX, value: mail.example.com, priority: 0}]", "no address"},
		{"proxied mail server", "records: [{name: '@', type: MX, value: mail.example.com, priority: 0}, {name: mail, type: A, value: 192.0.2.1, proxied: true}]", "proxied, which stops email"},
		{"MX with no email", "email: {provider: none}\nrecords: [{name: '@', type: MX, value: mx.example.net, priority: 0}]", "doesn't use one"},
		{"kept and dropped", "records: [{name: a, type: A, value: 192.0.2.1}]\ndropped: [{name: a}]", "narrow it"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, report := section(t, strings.ReplaceAll(tt.text, "'", `"`)).Setup(domain, catalog(t))
			if len(report.Mistakes) != 1 || !strings.Contains(report.Mistakes[0].Text, tt.want) {
				t.Errorf("mistakes = %+v, want one with %q", report.Mistakes, tt.want)
			}
		})
	}
	_, report := section(t, "records: []").Setup("blog.example.com", catalog(t))
	if len(report.Mistakes) != 1 {
		t.Errorf("a subdomain gives %v, want a mistake", report.Mistakes)
	}
	// Cloudflare flattens a CNAME at the bare domain, so mail may be beside it.
	_, report = section(t, `records: [{name: "@", type: CNAME, value: a.example.net}, {name: "@", type: MX, value: b.example.net, priority: 1}]`).Setup(domain, catalog(t))
	if len(report.Mistakes) != 0 {
		t.Errorf("CNAME and MX at the bare domain: %v", report.Mistakes)
	}
}

// oldZone is a small business on shared hosting, with email at Google.
const oldZone = `
example.com. NS ns1.oldhost.example.
example.com. A 192.0.2.10
www.example.com. CNAME example.com.
shop.example.com. CNAME shops.example.net.
ftp.example.com. A 192.0.2.10
example.com. MX 1 aspmx.l.google.com.
example.com. MX 5 alt1.aspmx.l.google.com.
example.com. TXT "v=spf1 include:_spf.google.com ~all"
google._domainkey.example.com. TXT "v=DKIM1; k=rsa; p=AAAA" "BBBB"
`

func lookup(t *testing.T, zone string, names ...string) *dns.Live {
	t.Helper()
	live, err := dnstest.New(t, func() string { return zone }).Client().Lookup(t.Context(), domain, names)
	if err != nil {
		t.Fatal(err)
	}
	return live
}

func liveLines(live *dns.Live) (out []string) {
	for _, r := range live.Records {
		out = append(out, r.Name+" "+r.Type+" "+r.Content())
	}
	slices.Sort(out)
	return out
}

func TestLookup(t *testing.T) {
	long := strings.Repeat("x", 250)
	live := lookup(t, oldZone+`
example.com. DS 1 13 2 AABB
odd-name.example.com. A 192.0.2.11
long.example.com. TXT "`+long+`" "`+long+`" "`+long+`"
_sip._tls.example.com. SRV 100 1 443 sip.example.net.
`, "odd-name", "long")
	want := []string{
		"@ A 192.0.2.10", "@ MX 1 aspmx.l.google.com", "@ MX 5 alt1.aspmx.l.google.com", "@ TXT v=spf1 include:_spf.google.com ~all",
		"_sip._tls SRV 100 1 443 sip.example.net", "ftp A 192.0.2.10", "google._domainkey TXT v=DKIM1; k=rsa; p=AAAABBBB",
		"long TXT " + long + long + long, "odd-name A 192.0.2.11", "shop CNAME shops.example.net", "www CNAME example.com",
	}
	if !slices.Equal(liveLines(live), want) {
		t.Errorf("records:\n%s\nwant:\n%s", strings.Join(liveLines(live), "\n"), strings.Join(want, "\n"))
	}
	if !live.DNSSEC || live.AtCloudflare() || !slices.Equal(live.Nameservers, []string{"ns1.oldhost.example"}) {
		t.Errorf("DNSSEC %t, at Cloudflare %t, nameservers %v", live.DNSSEC, live.AtCloudflare(), live.Nameservers)
	}
	// A wildcard answers for every common name; it must show up once.
	live = lookup(t, "example.com. NS ns.example.net.\n*.example.com. A 192.0.2.10\nshop.example.com. A 192.0.2.12\n")
	if !slices.Equal(liveLines(live), []string{"* A 192.0.2.10", "shop A 192.0.2.12"}) {
		t.Errorf("with a wildcard: %q", liveLines(live))
	}
	live = lookup(t, "else.example. A 192.0.2.1\n")
	if len(live.Nameservers)+len(live.Records) != 0 {
		t.Errorf("a domain nobody owns has %+v", live)
	}
	_, err := (&dns.Client{Servers: []string{"127.0.0.1:1"}, Timeout: 1e8}).Lookup(t.Context(), domain, nil)
	if !errors.Is(err, dns.ErrLookup) {
		t.Errorf("no server: err = %v, want ErrLookup", err)
	}
}

func check(t *testing.T, text, zone string) *dns.Report {
	t.Helper()
	args := dns.CheckArgs{Domain: domain, Section: section(t, text), Catalog: catalog(t), SiteHosts: []string{"www.example.com"}}
	if zone != "" {
		args.Live = lookup(t, zone)
	}
	_, report := dns.Check(args)
	return report
}

func texts(findings []dns.Finding) string {
	var all []string
	for _, f := range findings {
		all = append(all, f.Text)
		all = append(all, f.Add...)
	}
	return strings.Join(all, "\n")
}

func TestCheckAgainstLive(t *testing.T) {
	report := check(t, example, oldZone)
	mistakes := texts(report.Mistakes)
	for _, want := range []string{"ftp A 192.0.2.10 is live today and would vanish", "google._domainkey TXT", `- {name: google._domainkey, type: TXT, value: v=DKIM1; k=rsa; p=AAAABBBB}`} {
		if !strings.Contains(mistakes, want) {
			t.Errorf("mistakes lack %q:\n%s", want, mistakes)
		}
	}
	// The website moves, and Google's older servers give way to its new one.
	if len(report.Mistakes) != 2 || strings.Contains(texts(report.Warnings), "aspmx") {
		t.Errorf("mistakes:\n%s\nwarnings:\n%s", mistakes, texts(report.Warnings))
	}
	report = check(t, example+`  - {name: google._domainkey, type: TXT, value: v=DKIM1; k=rsa; p=AAAABBBB}
  - {name: _dmarc, type: TXT, value: v=DMARC1; p=none}
dropped: [{name: ftp}]
`, oldZone)
	if len(report.Mistakes)+len(report.Warnings) != 0 {
		t.Errorf("a complete file: %s\n%s", texts(report.Mistakes), texts(report.Warnings))
	}
	report = check(t, "email: {provider: google-workspace}", oldZone)
	if !strings.Contains(texts(report.Mistakes), "@ A 192.0.2.10 is the website today") {
		t.Errorf("no website: mistakes:\n%s", texts(report.Mistakes))
	}
}

func TestCheckWarns(t *testing.T) {
	const site = "website: {host: github-pages, account: x}\n"
	const mail = "example.com. NS ns.example.net.\nexample.com. A 192.0.2.10\nexample.com. MX 0 mail.example.com.\nmail.example.com. A 192.0.2.10\n"
	for _, tt := range []struct{ name, text, zone, want string }{
		{"no www", "records: [{name: '@', type: A, value: 192.0.2.1}]", "", "no www"},
		{"no SPF", "records: [{name: '@', type: MX, value: a.example.net, priority: 1}]", "", "no SPF"},
		{"no DKIM", "email: {provider: google-workspace}", "", "Google Admin console"},
		{"no DMARC", "email: {provider: google-workspace}", "", "- {name: _dmarc, type: TXT, value: v=DMARC1; p=none}"},
		{"old server", "records: [{name: '@', type: A, value: 192.0.2.10}]", "example.com. NS ns.example.net.\nexample.com. A 192.0.2.10\n", "still points at 192.0.2.10"},
		{"DNSSEC", site, "example.com. NS ns.example.net.\nexample.com. DS 1 13 2 AABB\n", "DNSSEC is on"},
		{"changed", "records: [{name: shop, type: A, value: 192.0.2.2}]", "example.com. NS ns.example.net.\nshop.example.com. A 192.0.2.1\n", "shop A is 192.0.2.1 today, and the file changes it to A 192.0.2.2"},
		{"email moves", "email: {provider: google-workspace}", "example.com. NS ns.example.net.\nexample.com. MX 5 mx.example.net.\n", "@ MX is 5 mx.example.net today"},
		{"email at the old host", site + "records: [{name: '@', type: MX, value: mail.example.com, priority: 0}, {name: mail, type: A, value: 192.0.2.10}]", mail, "ends your email"},
		{"tied forwarding", "records: [{name: '@', type: MX, value: eforward1.registrar-servers.com, priority: 10}]", "", "Namecheap"},
		{"CAA", "records: [{name: '@', type: CAA, value: 0 issue pki.example}]", "", "CAA"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report := check(t, strings.ReplaceAll(tt.text, "'", `"`), tt.zone)
			if !strings.Contains(texts(report.Warnings), tt.want) {
				t.Errorf("warnings:\n%s\nwant %q; mistakes:\n%s", texts(report.Warnings), tt.want, texts(report.Mistakes))
			}
		})
	}
	report := check(t, site+`records: [{name: "@", type: CAA, value: 0 issue pki.example}]`, "")
	if !strings.Contains(texts(report.Mistakes), "letsencrypt.org") {
		t.Errorf("a CAA record that blocks GitHub: %s", texts(report.Mistakes))
	}
	report = check(t, "email: {provider: microsoft-365}", "example.com. NS ns.example.net.\nexample.com. MX 0 example-com.mail.protection.outlook.com.\n")
	if !strings.Contains(texts(report.Mistakes), `- {name: '@', type: MX, value: example-com.mail.protection.outlook.com, priority: 0}`) {
		t.Errorf("Microsoft 365 without its MX: %s", texts(report.Mistakes))
	}
	// Cloudflare adds these records itself, so nothing about them is wrong.
	report = check(t, "email: {provider: cloudflare-email-routing}\nrecords: [{name: _dmarc, type: TXT, value: v=DMARC1; p=none}]", `
example.com. NS ada.ns.cloudflare.com.
example.com. MX 1 route1.mx.cloudflare.net.
example.com. TXT "v=spf1 include:_spf.mx.cloudflare.net ~all"
cf2024-1._domainkey.example.com. TXT "v=DKIM1; p=AAAA"
`)
	if len(report.Mistakes)+len(report.Warnings) != 0 {
		t.Errorf("Email Routing: %s\n%s", texts(report.Mistakes), texts(report.Warnings))
	}
	report = check(t, "email: {provider: none}", mail)
	if !strings.Contains(texts(report.Mistakes), "@ MX 0 mail.example.com is live today") {
		t.Errorf("turning email off without dropping its server: %s", texts(report.Mistakes))
	}
}

func TestReplaces(t *testing.T) {
	setup, _ := section(t, example).Setup(domain, catalog(t))
	priority := 5
	for _, tt := range []struct {
		r    dns.Record
		want bool
	}{
		{dns.Record{Name: "@", Type: "A", Value: "192.0.2.10"}, true},
		{dns.Record{Name: "www", Type: "A", Value: "192.0.2.10"}, true},
		{dns.Record{Name: "shop", Type: "AAAA", Value: "2001:db8::1"}, true},
		{dns.Record{Name: "@", Type: "MX", Value: "mx.example.net", Priority: &priority}, true},
		{dns.Record{Name: "@", Type: "TXT", Value: "v=spf1 -all"}, true},
		{dns.Record{Name: "@", Type: "TXT", Value: "google-site-verification=x"}, false},
		{dns.Record{Name: "blog", Type: "A", Value: "192.0.2.10"}, false},
		{dns.Record{Name: "shop", Type: "TXT", Value: "x"}, false},
	} {
		if got := setup.Replaces(tt.r); got != tt.want {
			t.Errorf("Replaces(%s %s %s) = %t, want %t", tt.r.Name, tt.r.Type, tt.r.Value, got, tt.want)
		}
	}
	setup, _ = section(t, "records: [{name: shop, type: A, value: 192.0.2.1}]").Setup(domain, catalog(t))
	if setup.Replaces(dns.Record{Name: "shop", Type: "AAAA", Value: "2001:db8::1"}) {
		t.Error("an A record in records: replaces an AAAA record that the file doesn't name")
	}
}

func TestReadZoneFile(t *testing.T) {
	records, left, err := dns.ReadZoneFile(strings.NewReader(`$ORIGIN example.com.
$TTL 1h
@	IN	SOA	ns1.old.example. admin.example.com. ( 2026123001 ; serial
		7200 3600 1209600 3600 )
	IN	NS	ns1.old.example.
	IN	A	192.0.2.10
	IN	MX	10 mail
mail	300 IN	A	192.0.2.10
_sip._tcp SRV 10 5 5060 sip.example.net.
@	CAA	0 issue "letsencrypt.org"
sub	NS	ns.else.example.
txt	TXT	"semi;colon \"quoted\" " "joined"
odd	HINFO	"a" "b"
other.example. A 192.0.2.1
`), domain)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range records {
		got = append(got, r.Name+" "+r.Type+" "+r.Content())
	}
	want := []string{
		"@ A 192.0.2.10", "@ MX 10 mail.example.com", "mail A 192.0.2.10", "_sip._tcp SRV 10 5 5060 sip.example.net",
		`@ CAA 0 issue "letsencrypt.org"`, "sub NS ns.else.example", `txt TXT semi;colon "quoted" joined`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("records:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(left) != 2 {
		t.Errorf("left out %q, want the HINFO and the other domain's", left)
	}
	for _, bad := range []string{"", "nonsense here\n", "$INCLUDE /etc/passwd\n"} {
		_, _, err = dns.ReadZoneFile(strings.NewReader(bad), domain)
		if !errors.Is(err, dns.ErrZoneFile) {
			t.Errorf("%q: err = %v, want ErrZoneFile", bad, err)
		}
	}
}

// Each draft must load, and say only what the domain has today.
func TestDraft(t *testing.T) {
	draft := func(hosts []string, live *dns.Live) (string, *dns.Section) {
		text := dns.Draft(dns.DraftArgs{Domain: domain, SiteHosts: hosts, Catalog: catalog(t), Live: live})
		var doc struct {
			DNS map[string]*dns.Section `yaml:"dns"`
		}
		dec := yaml.NewDecoder(strings.NewReader(text))
		dec.KnownFields(true)
		err := dec.Decode(&doc)
		if err != nil {
			t.Fatalf("%v in:\n%s", err, text)
		}
		// Every commented line must work once its # is gone.
		open := strings.NewReplacer("      # - {", "      - {", "    # website:", "    website:", "    # email:", "    email:").Replace(text)
		err = yaml.Unmarshal([]byte(open), &doc)
		if err != nil {
			t.Errorf("uncommented: %v in:\n%s", err, open)
		}
		doc.DNS = nil
		err = yaml.Unmarshal([]byte(text), &doc)
		if err != nil {
			t.Fatal(err)
		}
		return text, doc.DNS[domain]
	}
	text, s := draft([]string{"example.com"}, lookup(t, oldZone))
	if s.Website != nil || s.Email == nil || s.Email.Provider != "google-workspace" || len(s.Records) != 3 {
		t.Errorf("section = %+v from:\n%s", s, text)
	}
	for _, want := range []string{"# Today: @ A 192.0.2.10", "# - {name: _dmarc", "# - {name: booking"} {
		if !strings.Contains(text, want) {
			t.Errorf("draft lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "# - {name: shop") {
		t.Errorf("draft offers a shop to a domain that has one:\n%s", text)
	}
	text, s = draft([]string{"example.com"}, nil)
	if s != nil && len(s.Records) > 0 || !strings.Contains(text, "# - {name: shop") {
		t.Errorf("offline draft:\n%s", text)
	}
	// The domain's own site isn't this one, so its records stay.
	text, s = draft([]string{"blog.example.com"}, lookup(t, oldZone+"blog.example.com. A 192.0.2.20\n"))
	if len(s.Records) != 5 || !strings.Contains(text, "# Today: blog A 192.0.2.20") || !strings.Contains(text, "# - {name: blog, type: CNAME, value: your-github-name.github.io, proxied: true}") {
		t.Errorf("subdomain draft has %d records:\n%s", len(s.Records), text)
	}
}
