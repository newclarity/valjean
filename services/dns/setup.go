package dns

import (
	"fmt"
	"slices"
	"strings"
)

// The purposes a record can come from. Records from the records: list have
// none.
const (
	ForWebsite = "website"
	ForEmail   = "email"
)

// Want is a record the site file asks for, and what for.
type Want struct {
	Record
	Purpose string
}

// Setup is every record that a domain's section stands for.
type Setup struct {
	Domain string
	Wants  []Want
	// Host and Email are the providers' pages, or nil. NoEmail is true for a
	// domain that gets no mail.
	Host    *Page
	Email   *Page
	NoEmail bool
}

// Finding is one thing the user should know, with lines to add to the site
// file when that would settle it.
type Finding struct {
	Text string
	Add  []string
}

// Report is what a check found.
type Report struct {
	Mistakes []Finding
	Warnings []Finding
	add      []string
}

// problem reports a mistake, which makes a check fail.
func (r *Report) problem(format string, args ...any) {
	r.Mistakes = append(r.Mistakes, Finding{Text: fmt.Sprintf(format, args...), Add: r.add})
	r.add = nil
}

// warn reports something that may be all right.
func (r *Report) warn(format string, args ...any) {
	r.Warnings = append(r.Warnings, Finding{Text: fmt.Sprintf(format, args...), Add: r.add})
	r.add = nil
}

// adding gives the next finding lines to add.
func (r *Report) adding(lines ...string) *Report {
	r.add = lines
	return r
}

// Err is an error that holds every mistake, or nil.
func (r *Report) Err(domain string) error {
	var errs []error

	for _, m := range r.Mistakes {
		errs = append(errs, NewErr(ErrMistakes, "domain", domain, "reason", m.Text))
	}
	return CombineErrs(errs)
}

// Setup turns a section into records, and reports the mistakes that show
// without looking anything up.
func (s *Section) Setup(domain string, catalog *Catalog) (setup *Setup, report *Report) {
	var err error

	setup = &Setup{Domain: domain}
	report = &Report{}
	err = CheckDomain(domain)
	if err != nil {
		report.problem("%s isn't a whole domain; list a site on a subdomain under its domain's records", domain)
		goto end
	}
	setup.website(s.Website, catalog, report)
	setup.records(s.Records, report)
	setup.email(s.Email, catalog, report)
	setup.checkTogether(report)
	setup.checkMail(report)
	setup.checkDropped(s.Dropped, report)
end:
	return setup, report
}

func (s *Setup) website(w *Website, catalog *Catalog, report *Report) {
	var page *Page
	var proxied bool

	if w == nil {
		return
	}
	page = catalog.Hosts[w.Host]
	if page == nil {
		report.problem("website: host %q isn't supported (known: %s); put another host's records under records:", w.Host, names(catalog.Hosts))
		return
	}
	s.Host = page
	if page.NeedsAccount() && !rePageName.MatchString(strings.ToLower(w.Account)) {
		report.problem("website: %s needs account:, your account name there", w.Host)
		return
	}
	proxied = w.Proxied == nil || *w.Proxied
	for _, r := range page.Records {
		r = page.fill(r, w.Account)
		r.Proxied = proxied && r.IsAddress()
		s.Wants = append(s.Wants, Want{Record: r, Purpose: ForWebsite})
	}
}

func (s *Setup) records(records []Record, report *Report) {
	var reason string

	for _, r := range records {
		r = clean(r)
		reason = problemWith(r, s.Domain)
		if reason != "" {
			report.problem("records: %s %s: %s", r.Name, r.Type, reason)
			continue
		}
		s.Wants = append(s.Wants, Want{Record: r})
	}
}

// email adds the provider's records, except where the records: list has one
// that does the same job, such as an SPF record that names more senders.
func (s *Setup) email(e *Email, catalog *Catalog, report *Report) {
	var extra []Record

	switch {
	case e == nil:
		return
	case e.Provider == NoEmail:
		s.NoEmail = true
		extra = []Record{
			{Name: Apex, Type: TXT, Value: "v=spf1 -all"},
			{Name: "_dmarc", Type: TXT, Value: "v=DMARC1; p=reject"},
		}
	case catalog.Emails[e.Provider] == nil:
		report.problem("email: provider %q isn't supported (known: %s); put another provider's records under records:", e.Provider, names(catalog.Emails, NoEmail))
		return
	default:
		s.Email = catalog.Emails[e.Provider]
		extra = s.Email.Records
	}
	if s.has(Apex, isMX) && (s.NoEmail || s.addsMX()) {
		report.problem("records: has a mail server (MX) for %s, but email: is %s, which doesn't use one from this file", s.Domain, e.Provider)
	}
	for _, r := range extra {
		if s.has(r.Name, func(other Record) bool { return sameJob(r, other) }) {
			if r.IsSPF() {
				s.checkSPF(r, report)
			}
			continue
		}
		s.Wants = append(s.Wants, Want{Record: r, Purpose: ForEmail})
	}
}

// addsMX reports whether the email provider makes its own MX records.
func (s *Setup) addsMX() bool {
	return s.Email != nil && slices.ContainsFunc(s.Email.ProviderAdds, func(m Match) bool { return m.Type == MX })
}

// checkSPF warns when the user's own SPF record leaves the provider out.
func (s *Setup) checkSPF(provider Record, report *Report) {
	for _, part := range strings.Fields(provider.Value) {
		if strings.HasPrefix(part, "include:") && !s.has(Apex, func(r Record) bool { return r.IsSPF() && strings.Contains(r.Value, part) }) {
			report.warn("your SPF record doesn't have %s, so email you send through %s may be treated as spam", part, s.Email.Name)
		}
	}
}

func isMX(r Record) bool { return r.Type == MX }

// has reports whether a wanted record with a name passes a test.
func (s *Setup) has(name string, test func(Record) bool) bool {
	return slices.ContainsFunc(s.Wants, func(w Want) bool { return w.Name == name && test(w.Record) })
}

// sameJob reports whether only one of two records with the same name can be
// right: having both would split or break what they are for.
func sameJob(a, b Record) (same bool) {
	switch {
	case a.IsDKIM() && b.IsDKIM():
		same = true
	case a.IsAddress() && b.IsAddress():
		same = a.Type == b.Type || a.Type == CNAME || b.Type == CNAME
	case a.Type == TXT && b.Type == TXT:
		same = a.IsSPF() && b.IsSPF() || a.IsDMARC() && b.IsDMARC()
	default:
		same = a.Type == b.Type && (a.Type == MX || a.Type == NS)
	}
	return same
}

// checkTogether finds records that can't be there at the same time.
func (s *Setup) checkTogether(report *Report) {
	var a, b Want
	var told map[string]bool

	told = map[string]bool{}
	for i := range s.Wants {
		for j := range i {
			a, b = s.Wants[j], s.Wants[i]
			if a.Name != b.Name || told[a.Name] {
				continue
			}
			told[a.Name] = true
			switch {
			case a.Same(b.Record):
				report.problem("%s %s %s is there twice", a.Name, a.Type, a.Value)
			case a.IsAddress() && b.IsAddress() && a.Purpose != b.Purpose:
				report.problem("website: already has the records for %s; take %s out of records:", a.Name, a.Name)
			case a.IsSPF() && b.IsSPF():
				report.problem("%s has two SPF records, and only one can work; join them into one line", a.Name)
			case a.Type == CNAME && b.Type == CNAME:
				report.problem("%s has two CNAME records, and a name can have only one", a.Name)
			case a.Type == CNAME || b.Type == CNAME:
				// At Cloudflare the bare domain's CNAME may be beside mail records.
				if a.Name == Apex && !(a.IsAddress() && b.IsAddress()) {
					told[a.Name] = false
					continue
				}
				report.problem("%s has a CNAME record and a record of type %s; a name with a CNAME can have nothing else", a.Name, otherThan(CNAME, a.Type, b.Type))
			case a.Type != b.Type && (a.Type == NS || b.Type == NS):
				report.problem("%s has an NS record and a record of type %s; a name with NS records can have nothing else", a.Name, otherThan(NS, a.Type, b.Type))
			default:
				told[a.Name] = false
			}
		}
	}
}

func otherThan(not, a, b string) string {
	if a == not {
		a = b
	}
	return a
}

// checkMail finds mail servers that couldn't get mail.
func (s *Setup) checkMail(report *Report) {
	var name string
	var ok bool
	var at Want

	for _, w := range s.Wants {
		if w.Type != MX {
			continue
		}
		name, ok = ShortName(w.Value, s.Domain)
		if !ok {
			continue
		}
		at, ok = s.server(name)
		switch {
		case !ok:
			report.problem("the mail server %s has no address; add an A record for %s", w.Value, name)
		case at.Purpose == ForWebsite:
			report.problem("email would go to the new web host, which takes none: the mail server %s leads to the website. "+
				"Give the mail server a name of its own, such as mail, with the address it has today", w.Value)
		case at.Proxied:
			report.problem("the mail server %s is proxied, which stops email; take proxied: out of its record", w.Value)
		}
	}
}

// server follows a name's CNAMEs inside the domain to the record that says
// where its server is.
func (s *Setup) server(name string) (at Want, ok bool) {
	var i int
	var next string
	var inside bool

	for range len(s.Wants) {
		i = slices.IndexFunc(s.Wants, func(w Want) bool { return w.Name == name && w.IsAddress() })
		if i < 0 {
			at, ok = Want{}, false
			break
		}
		at, ok = s.Wants[i], true
		next, inside = ShortName(at.Value, s.Domain)
		if at.Type != CNAME || !inside {
			break
		}
		name = next
	}
	return at, ok
}

func (s *Setup) checkDropped(dropped []Match, report *Report) {
	for _, m := range dropped {
		if m.Name == "" {
			report.problem("dropped: each entry needs a name")
			continue
		}
		for _, w := range s.Wants {
			if m.Matches(w.Record) {
				report.problem("dropped: %s %s is also a record this file asks for; narrow it with a type and value", w.Name, w.Type)
				break
			}
		}
	}
}

// Replaces reports whether a record at Cloudflare that the file doesn't have
// must go, because it does the same job as one the file has. Any other record
// is left alone.
func (s *Setup) Replaces(live Record) (yes bool) {
	switch {
	case s.Email != nil && s.Email.adds(live):
	case live.Name == Apex && live.Type == MX && (s.Email != nil || s.NoEmail):
		// Two providers' mail servers would share the email between them.
		yes = !slices.ContainsFunc(s.asked(), func(a Ask) bool { return a.Type == MX }) || s.has(Apex, isMX)
	case live.Name == Apex && live.IsSPF() && s.addsMX():
		yes = true
	default:
		yes = slices.ContainsFunc(s.Wants, func(w Want) bool {
			return w.Name == live.Name && (sameJob(w.Record, live) || w.Purpose == ForWebsite && live.IsAddress())
		})
	}
	return yes
}

// asked lists what the email provider needs the user to look up.
func (s *Setup) asked() (asks []Ask) {
	if s.Email != nil {
		asks = s.Email.AskUser
	}
	return asks
}
