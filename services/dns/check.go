package dns

import (
	"regexp"
	"slices"
	"strings"
)

// CheckArgs is what Check compares.
type CheckArgs struct {
	Domain  string
	Section *Section
	Catalog *Catalog
	// SiteHosts are the host names the WordPress site was served from.
	SiteHosts []string
	// Live is the domain's DNS today. Nil means it couldn't be looked up.
	Live *Live
}

// reTiedForwarding matches the mail servers of free email forwarding that a
// DNS provider runs only for domains whose nameservers are its own.
var reTiedForwarding = regexp.MustCompile(`^eforward\d*\.registrar-servers\.com$`)

// Check reports the section's mistakes, what is live but not in it, and what
// is probably missing.
func Check(args CheckArgs) (setup *Setup, report *Report) {
	setup, report = args.Section.Setup(args.Domain, args.Catalog)
	if len(report.Mistakes) > 0 && len(setup.Wants) == 0 {
		goto end
	}
	if args.Live != nil {
		setup.compareLive(args, report)
		setup.checkOldServer(args, report)
	}
	setup.checkMissing(args.Live, report)
	setup.checkForwarding(report)
	setup.checkCAA(report)
end:
	return setup, report
}

// SiteNames are the names in a domain that the WordPress site answered at.
func SiteNames(domain string, hosts []string) (list []string) {
	var name string
	var ok bool

	for _, h := range hosts {
		name, ok = ShortName(h, domain)
		if !ok {
			continue
		}
		for _, n := range []string{name, strings.TrimPrefix(name, "www.")} {
			if n == "www" {
				n = Apex
			}
			if !slices.Contains(list, n) {
				list = append(list, n)
			}
		}
	}
	if slices.Contains(list, Apex) {
		list = append(list, "www")
	}
	return list
}

// compareLive reports each live record that would vanish or change.
func (s *Setup) compareLive(args CheckArgs, report *Report) {
	var changed []string
	var key string
	var gone []Record
	var email *Page

	for _, r := range args.Live.Records {
		switch {
		case s.has(r.Name, r.Same),
			slices.ContainsFunc(args.Section.Dropped, func(m Match) bool { return m.Matches(r) }),
			s.Email != nil && s.Email.adds(r):
			continue
		case !s.covers(r):
			gone = append(gone, r)
			continue
		}
		key = r.Name + " " + r.Type
		if slices.Contains(changed, key) || !s.tellChange(r, args.Live) {
			continue
		}
		changed = append(changed, key)
		report.warn("%s %s is %s today, and the file changes it to %s", r.Name, r.Type, r.Content(), s.instead(r))
	}
	if s.Email == nil && !s.NoEmail {
		email = args.Catalog.emailOf(gone)
	}
	if email != nil {
		report.adding("email: {provider: "+email.Name+"}").problem("%s runs the email today, and the file doesn't say so; add email:", email.Name)
	}
	for _, r := range gone {
		if email == nil || !email.covers(r) {
			s.vanishes(r, args, report)
		}
	}
	if args.Live.DNSSEC && !args.Live.AtCloudflare() {
		report.warn("DNSSEC is on. Turn it off at your registrar before you switch nameservers, or the domain can become unreachable")
	}
	if args.Live.DNSSECUnknown {
		report.warn("couldn't tell whether DNSSEC is on; if it is, turn it off at your registrar before you switch nameservers")
	}
}

// covers reports whether the file has something else in a live record's place.
func (s *Setup) covers(r Record) bool {
	if r.Type == MX && r.Name == Apex && s.addsMX() || r.Name == Apex && r.IsSPF() && s.addsMX() {
		return true
	}
	return s.has(r.Name, func(w Record) bool { return sameJob(w, r) || w.IsAddress() && r.IsAddress() })
}

// tellChange reports whether the user may not expect a change. A website that
// moves to its new host is expected, and so are a provider's newer servers.
// Cloudflare shows its own addresses instead of a proxied record's.
func (s *Setup) tellChange(r Record, live *Live) (tell bool) {
	switch {
	case r.IsAddress() && live.AtCloudflare():
	case r.IsAddress():
		tell = !slices.ContainsFunc(s.Wants, func(w Want) bool { return w.Name == r.Name && w.Purpose == ForWebsite })
	case r.Type == MX && s.Email != nil && s.Email.Owns(r.Value):
	default:
		tell = true
	}
	return tell
}

func (s *Setup) instead(r Record) (text string) {
	var parts []string

	for _, w := range s.Wants {
		if w.Name == r.Name && (sameJob(w.Record, r) || w.IsAddress() && r.IsAddress()) {
			parts = append(parts, w.Type+" "+w.Content())
		}
	}
	text = strings.Join(parts, ", ")
	if text == "" && s.Email != nil {
		text = "what " + s.Email.Name + " adds"
	}
	return text
}

// vanishes reports a live record that has no place in the file.
func (s *Setup) vanishes(r Record, args CheckArgs, report *Report) {
	if r.IsAddress() && slices.Contains(SiteNames(args.Domain, args.SiteHosts), r.Name) {
		report.problem("%s %s %s is the website today, and the file doesn't say where %s goes; set website:, or add its new record",
			r.Name, r.Type, r.Value, FullName(r.Name, args.Domain))
		return
	}
	report.adding(r.Line()).problem("%s %s %s is live today and would vanish after the switch; add it to records:, or list it under dropped:",
		r.Name, r.Type, r.Content())
}

// checkOldServer warns about what still depends on the WordPress host.
func (s *Setup) checkOldServer(args CheckArgs, report *Report) {
	var old []Record

	for _, name := range SiteNames(args.Domain, args.SiteHosts) {
		for _, r := range args.Live.at(name) {
			if !r.IsAddress() {
				continue
			}
			old = append(old, r)
			if !args.Live.AtCloudflare() && slices.ContainsFunc(s.Wants, func(w Want) bool { return w.Purpose == "" && w.Same(r) }) {
				report.warn("%s still points at %s, where the site is today; if that is your WordPress host, change it to the new one", r.Name, r.Value)
			}
		}
	}
	for _, w := range s.Wants {
		name, inside := ShortName(w.Value, args.Domain)
		if w.Type != MX || !inside {
			continue
		}
		for _, r := range args.Live.at(name) {
			if !slices.ContainsFunc(old, func(o Record) bool { return o.Type == r.Type && o.Value == r.Value }) {
				continue
			}
			report.warn("your email is on the same server as the WordPress site, so closing that hosting account ends your email. " +
				"Cloudflare Email Routing (email: {provider: cloudflare-email-routing}) is free and forwards email to an inbox you have. " +
				"Save your old email before you close the account")
			return
		}
	}
}

// checkMissing recommends the records that most domains should have.
func (s *Setup) checkMissing(live *Live, report *Report) {
	var mail, dkim bool

	isAddress := Record.IsAddress
	if s.has(Apex, isAddress) && !s.has("www", isAddress) {
		report.adding(Record{Name: "www", Type: CNAME, Value: s.Domain}.Line()).
			warn("there is no www, so www.%s won't work", s.Domain)
	}
	mail = s.has(Apex, isMX)
	if s.Email != nil && !mail && !s.addsMX() {
		s.askFor(MX, live, report)
	}
	if !mail && s.Email == nil {
		return
	}
	if !s.has(Apex, Record.IsSPF) && !s.addsMX() {
		report.warn("there is no SPF record, so email you send may be treated as spam; your email provider has the line to add")
	}
	dkim = slices.ContainsFunc(s.Wants, func(w Want) bool { return w.IsDKIM() }) || s.addsMX()
	if !dkim && !s.askFor("", live, report) {
		report.warn("there is no DKIM record, so email you send may be treated as spam; your email provider has the line to add")
	}
	if !s.has("_dmarc", Record.IsDMARC) {
		report.adding(Record{Name: "_dmarc", Type: TXT, Value: "v=DMARC1; p=none"}.Line()).
			warn("there is no DMARC record, which email providers look for in email from your domain")
	}
}

// askFor reports the records that only the user can get from the provider:
// those of one type, or those for DKIM. It shows the live value when there is
// one.
func (s *Setup) askFor(recordType string, live *Live, report *Report) (asked bool) {
	var line string

	for _, a := range s.asked() {
		wanted := Record{Name: a.Name, Type: a.Type, Value: "..."}
		if recordType != a.Type && !(recordType == "" && wanted.IsDKIM()) {
			continue
		}
		asked = true
		if a.Type == MX {
			priority := 0
			wanted.Priority = &priority
		}
		line = wanted.Line()
		if live != nil {
			for _, r := range live.at(a.Name) {
				if r.Type == a.Type {
					line = r.Line()
				}
			}
		}
		if recordType == MX {
			report.adding(line).problem("%s needs a mail server (MX) that differs for each account: %s", s.Email.Name, a.Note)
			continue
		}
		report.adding(line).warn("%s %s is missing, so email you send may be treated as spam: %s", a.Name, a.Type, a.Note)
	}
	return asked
}

func (s *Setup) checkForwarding(report *Report) {
	for _, w := range s.Wants {
		if w.Type == MX && reTiedForwarding.MatchString(w.Value) {
			report.warn("Namecheap forwards your email only while the domain uses Namecheap's nameservers, so it stops after the switch. " +
				"Cloudflare Email Routing (email: {provider: cloudflare-email-routing}) is a free replacement")
			return
		}
	}
}

// checkCAA points out records that limit who may issue certificates.
func (s *Setup) checkCAA(report *Report) {
	var limits, allowed bool

	for _, w := range s.Wants {
		if w.Type == CAA && w.Name == Apex && strings.Contains(w.Value, " issue ") {
			limits = true
			allowed = allowed || strings.Contains(w.Value, "letsencrypt.org")
		}
	}
	switch {
	case limits && !allowed && s.Host != nil && s.Host.Name == "github-pages":
		report.adding(Record{Name: Apex, Type: CAA, Value: `0 issue "letsencrypt.org"`}.Line()).
			problem("your CAA records keep GitHub Pages from getting its HTTPS certificate, which comes from letsencrypt.org")
	case limits:
		report.warn("your CAA records limit who can issue the site's HTTPS certificate; make sure that your new host's issuer is one of them")
	}
}
