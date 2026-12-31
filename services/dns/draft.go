package dns

import (
	"slices"
	"strings"
)

// Sorted is what a domain's current records become in a site file.
type Sorted struct {
	// Email is the provider that the mail servers belong to, or nil.
	Email *Page
	// Records go in the records: list.
	Records []Record
	// Website are where the site is today, which is about to change.
	Website []Record
	// Covered are records that email: stands for.
	Covered []Record
}

// Sort decides where each current record goes. siteNames are the names the
// website answers at.
func Sort(records []Record, siteNames []string, catalog *Catalog) (s Sorted) {
	s.Email = catalog.emailOf(records)
	for _, r := range records {
		switch {
		case r.IsAddress() && slices.Contains(siteNames, r.Name):
			s.Website = append(s.Website, r)
		case s.Email != nil && s.Email.covers(r):
			s.Covered = append(s.Covered, r)
		default:
			s.Records = append(s.Records, r)
		}
	}
	return s
}

// covers reports whether naming the provider in email: takes care of a record.
func (p *Page) covers(r Record) bool {
	return p.adds(r) || slices.ContainsFunc(p.Records, r.Same) ||
		isMX(r) && r.Name == Apex && p.Owns(r.Value) && slices.ContainsFunc(p.Records, isMX)
}

// readyMade is a common record to offer, commented out.
type readyMade struct {
	name, recordType, value, note string
	// has reports whether a record the domain has makes this one needless.
	has func(Record) bool
}

func named(names ...string) func(Record) bool {
	return func(r Record) bool { return slices.Contains(names, r.Name) }
}

func startsWith(start string) func(Record) bool {
	return func(r Record) bool { return r.Type == TXT && strings.HasPrefix(r.Value, start) }
}

func pointsAt(domains ...string) func(Record) bool {
	return func(r Record) bool {
		return slices.ContainsFunc(domains, func(d string) bool { return strings.Contains(r.Value, d) })
	}
}

var readyMades = []readyMade{
	{"shop", CNAME, "shops.example.net", "an online store on its own subdomain", named("shop", "store")},
	{"blog", CNAME, "blogs.example.net", "a blog somewhere else", named("blog")},
	{"docs", CNAME, "docs.example.net", "documentation or a help center", named("docs", "help", "support")},
	{"booking", CNAME, "booking.example.net", "a booking or appointment service", named("booking", "book")},
	{"status", CNAME, "status.example.net", "a status page", named("status")},
	{"selector._domainkey", TXT, "v=DKIM1; k=rsa; p=...", "DKIM, which signs email you send; your email provider gives the rest", Record.IsDKIM},
	{"_dmarc", TXT, "v=DMARC1; p=none", "DMARC, which anyone who sends email from the domain needs", Record.IsDMARC},
	{"k2._domainkey", CNAME, "dkim2.mcsv.net", "Mailchimp newsletters; add k3 with dkim3.mcsv.net too", pointsAt("mcsv.net")},
	{Apex, TXT, "v=spf1 include:first.example.net include:second.example.net ~all", "SPF, when several services send email: one line that names them all", nil},
	{Apex, TXT, "google-site-verification=...", "proving to Google Search Console that the domain is yours", startsWith("google-site-verification=")},
	{"...", CNAME, "verify.bing.com", "proving it to Bing, which gives you the name", pointsAt("verify.bing.com")},
	{Apex, TXT, "facebook-domain-verification=...", "proving it to Facebook", startsWith("facebook-domain-verification=")},
	{Apex, TXT, "apple-domain=...", "proving it to Apple", startsWith("apple-domain")},
	{"autodiscover", CNAME, "autodiscover.example.net", "Outlook to find the email settings", named("autodiscover", "_autodiscover._tcp")},
	{"autoconfig", CNAME, "autoconfig.example.net", "Thunderbird to find the email settings", named("autoconfig")},
	{"mail", A, "192.0.2.1", "the mail server, when your email stays at the old web host", named("mail")},
}

// DraftArgs describes a domain for Draft.
type DraftArgs struct {
	Domain    string
	SiteHosts []string
	Catalog   *Catalog
	// Live is nil when the domain couldn't be looked up.
	Live *Live
}

// Draft writes the dns: part of a new site file: what the domain has today,
// and the common records it lacks, commented out.
func Draft(args DraftArgs) string {
	var b strings.Builder
	var sorted Sorted
	var siteNames []string
	var ownsApex, found bool

	siteNames = SiteNames(args.Domain, args.SiteHosts)
	ownsApex = slices.Contains(siteNames, Apex)
	b.WriteString("# ---------------------------------------------------------------------------\n")
	b.WriteString("# Stop here unless you want Valjean to move your domain's DNS to Cloudflare.\n")
	b.WriteString("# Converting your site doesn't need anything below.\n")
	b.WriteString("# ---------------------------------------------------------------------------\n\n")
	b.WriteString("# The domain's DNS. Edit it, then run `valjean dns check` with this file's name.\n")
	b.WriteString("# A line that starts with # creates nothing until you take the # away.\n")
	if args.Live != nil {
		b.WriteString("# A lookup can't find every record, so compare this with the list at your current\n")
		b.WriteString("# DNS provider, or export a zone file there and run `valjean dns import`.\n")
		sorted = Sort(args.Live.Records, siteNames, args.Catalog)
	}
	b.WriteString("dns:\n  " + args.Domain + ":\n")
	if ownsApex {
		b.WriteString("    # Where the new site is hosted. It becomes the records for " + args.Domain + " and www.\n")
		for _, r := range sorted.Website {
			b.WriteString("    # Today: " + r.Name + " " + r.Type + " " + r.Value + "\n")
		}
		b.WriteString("    # website: {host: github-pages, account: your-github-name}\n")
	}
	switch {
	case sorted.Email != nil:
		b.WriteString("    email: {provider: " + sorted.Email.Name + "}\n")
	case slices.ContainsFunc(sorted.Records, func(r Record) bool { return r.Name == Apex && r.Type == MX }):
		b.WriteString("    # Your mail servers are listed under records.\n")
	default:
		b.WriteString("    # Who runs the domain's email: " + names(args.Catalog.Emails) + ",\n")
		b.WriteString("    # or none when it gets no email. List another provider's records under records.\n")
		b.WriteString("    # email: {provider: google-workspace}\n")
	}
	b.WriteString("    records:\n")
	for _, r := range sorted.Records {
		b.WriteString("      " + r.Line() + "\n")
	}
	if !ownsApex {
		for _, name := range siteNames {
			b.WriteString("      # This site's new home:\n")
			for _, r := range sorted.Website {
				if r.Name == name {
					b.WriteString("      # Today: " + r.Name + " " + r.Type + " " + r.Value + "\n")
				}
			}
			b.WriteString("      # " + Record{Name: name, Type: CNAME, Value: "your-github-name.github.io", Proxied: true}.Line() + "\n")
		}
	}
	b.WriteString("      # Common records, for you to edit if you need them:\n")
	for _, m := range readyMades {
		found = m.has != nil && slices.ContainsFunc(append(slices.Clone(sorted.Records), sorted.Covered...), m.has)
		if !found && !slices.Contains(siteNames, m.name) || m.name == Apex && !found {
			b.WriteString("      # For " + m.note + ":\n")
			b.WriteString("      # " + Record{Name: m.name, Type: m.recordType, Value: m.value}.Line() + "\n")
		}
	}
	b.WriteString("    # Records that are live today and should go away:\n")
	b.WriteString("    # dropped:\n    #   - {name: ftp}\n\n")
	return b.String()
}
