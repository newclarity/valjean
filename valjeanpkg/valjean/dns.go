package valjean

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/migrate"
	"github.com/newclarity/valjean/services/dns"
	"github.com/newclarity/valjean/sitespec"
	"gopkg.in/yaml.v3"
)

// DNSArgs is what the dns commands need.
type DNSArgs struct {
	Context  context.Context
	SiteFile string
	// ZoneFile and Domain are for ImportDNS.
	ZoneFile string
	Domain   string
	Options  *Options
	Writer   cliutil.Writer
}

// loadSiteFile reads a site file for the dns and services commands, which
// need nothing to convert, and the provider pages.
func loadSiteFile(name string) (spec *sitespec.Spec, catalog *dns.Catalog, err error) {
	var fp dt.Filepath

	fp, err = AbsFilepath(name)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", name, err)
		goto end
	}
	spec, err = sitespec.Load(fp)
	if err != nil {
		goto end
	}
	err = spec.CheckNeighbors()
	if err != nil {
		goto end
	}
	catalog, err = loadCatalog()
end:
	return spec, catalog, err
}

// CheckDNS prints the records that a site file's dns section stands for, and
// reports mistakes and what is missing. It changes nothing.
func CheckDNS(args DNSArgs) (err error) {
	var spec *sitespec.Spec
	var catalog *dns.Catalog
	var errs []error

	spec, catalog, err = loadSiteFile(args.SiteFile)
	if err != nil {
		goto end
	}
	if len(spec.DNS) == 0 {
		err = NewErr(ErrNoDNS, spec.Filepath.ErrKV())
		goto end
	}
	for _, domain := range slices.Sorted(maps.Keys(spec.DNS)) {
		errs = append(errs, checkDomain(args.Context, args.Writer, spec, domain, catalog, true))
	}
	tellNewerPages(args.Context, args.Writer)
	err = CombineErrs(errs)
end:
	return err
}

// checkDomain checks one domain and prints what it finds, with the list of
// records when list is true.
func checkDomain(ctx context.Context, w cliutil.Writer, spec *sitespec.Spec, domain string, catalog *dns.Catalog, list bool) (err error) {
	var section *dns.Section
	var live *dns.Live
	var setup *dns.Setup
	var report *dns.Report
	var where string

	section = spec.DNS[domain]
	if section == nil {
		section = &dns.Section{}
	}
	if dns.CheckDomain(domain) == nil {
		live, err = dns.Default.Lookup(ctx, domain, sectionNames(section))
	}
	if err != nil {
		w.Printf("warning: nothing is compared with the DNS of %s today: %v\n", domain, err)
	}
	if live != nil && len(live.Nameservers) == 0 {
		w.Printf("warning: found no DNS for %s today, so nothing is compared with it\n", domain)
		live = nil
	}
	setup, report = dns.Check(dns.CheckArgs{Domain: domain, Section: section, Catalog: catalog, SiteHosts: spec.Domains, Live: live})
	if list {
		printWants(w, setup)
	}
	for _, m := range report.Mistakes {
		w.Printf("error: %s\n", m.Text)
		printLines(w, m.Add)
	}
	for _, m := range report.Warnings {
		w.Printf("warning: %s\n", m.Text)
		printLines(w, m.Add)
	}
	if list && setup.Email != nil && setup.Email.BeforeSwitching != "" {
		w.Printf("before you switch nameservers: %s\n", setup.Email.BeforeSwitching)
	}
	if live != nil && len(live.Nameservers) > 0 {
		where = " (its nameservers are " + strings.Join(live.Nameservers, ", ") + ")"
	}
	if list {
		w.Printf("A lookup can't find every record. Compare this list with the one at your current DNS provider%s.\n", where)
	}
	err = nil
	if len(report.Mistakes) > 0 {
		err = NewErr(dns.ErrMistakes, "domain", domain, "mistakes", len(report.Mistakes))
	}
	return err
}

func printLines(w cliutil.Writer, lines []string) {
	for _, line := range lines {
		w.Printf("    %s\n", line)
	}
}

// sectionNames lists the names a section mentions, to look up as well.
func sectionNames(s *dns.Section) (names []string) {
	for _, r := range s.Records {
		names = append(names, r.Name)
	}
	for _, m := range s.Dropped {
		names = append(names, m.Name)
	}
	return names
}

func printWants(w cliutil.Writer, setup *dns.Setup) {
	var name, kind int
	var notes []string

	w.Printf("%s: %s\n", setup.Domain, countOf(len(setup.Wants), "record", "records"))
	for _, want := range setup.Wants {
		name, kind = max(name, len(want.Name)), max(kind, len(want.Type))
	}
	for _, want := range setup.Wants {
		notes = nil
		if want.Purpose != "" {
			notes = append(notes, want.Purpose)
		}
		if want.Proxied {
			notes = append(notes, "proxied")
		}
		w.Printf("  %s\n", strings.TrimRight(fmt.Sprintf("%-*s  %-*s  %s  %s", name, want.Name, kind, want.Type, want.Content(), noteOf(notes)), " "))
	}
}

func noteOf(notes []string) (s string) {
	if len(notes) > 0 {
		s = "(" + strings.Join(notes, ", ") + ")"
	}
	return s
}

// drafter writes the dns section of new site files. Several WordPress sites
// may share a domain, and only one site file may have its DNS.
type drafter struct {
	args    InitArgs
	catalog *dns.Catalog
	in      map[string]dt.Filename
}

func newDrafter(args InitArgs) *drafter {
	return &drafter{args: args, in: map[string]dt.Filename{}}
}

func (d *drafter) draft(sf *migrate.StarterFile, hosts []string) (text string, err error) {
	var domain string
	var others []dt.Filepath
	var live *dns.Live

	domain = dns.WholeDomain(sf.Domain)
	if domain == "" {
		goto end
	}
	if d.in[domain] == "" {
		others, err = sitespec.Neighbors(sf.Filepath, domain)
		if err != nil {
			goto end
		}
		for _, other := range others {
			d.in[domain] = other.Base()
		}
	}
	if d.in[domain] != "" {
		text = fmt.Sprintf("# The DNS of %s is in %s.\n\n", domain, d.in[domain])
		goto end
	}
	d.in[domain] = sf.Filepath.Base()
	if d.catalog == nil {
		d.catalog, err = loadCatalog()
		if err != nil {
			goto end
		}
	}
	d.args.Writer.Printf("looking up the DNS of %s\n", domain)
	live, err = dns.Default.Lookup(d.args.Context, domain, nil)
	if err != nil {
		d.args.Writer.Printf("warning: the site file won't have today's DNS records: %v\n", err)
		live, err = nil, nil
	}
	if live != nil && len(live.Nameservers) == 0 {
		d.args.Writer.Printf("warning: found no DNS for %s today, so the site file has only examples\n", domain)
		live = nil
	}
	text = dns.Draft(dns.DraftArgs{Domain: domain, SiteHosts: hosts, Catalog: d.catalog, Live: live})
end:
	return text, err
}

// ImportDNS adds the records of a zone file to a site file's dns section.
func ImportDNS(args DNSArgs) (err error) {
	var spec *sitespec.Spec
	var catalog *dns.Catalog
	var fp dt.Filepath
	var data []byte
	var domain, text string
	var records []dns.Record
	var left []string
	var sorted dns.Sorted
	var section *dns.Section
	var setup *dns.Setup

	spec, catalog, err = loadSiteFile(args.SiteFile)
	if err != nil {
		goto end
	}
	domain, err = importDomain(spec, args.Domain)
	if err != nil {
		goto end
	}
	fp, err = AbsFilepath(args.ZoneFile)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", args.ZoneFile, err)
		goto end
	}
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(dns.ErrZoneFile, fp.ErrKV(), err)
		goto end
	}
	records, left, err = dns.ReadZoneFile(strings.NewReader(string(data)), domain)
	if err != nil {
		err = WithErr(err, fp.ErrKV())
		goto end
	}
	section = spec.DNS[domain]
	if section == nil {
		section = &dns.Section{}
	}
	setup, _ = section.Setup(domain, catalog)
	sorted = dns.Sort(newRecords(records, setup, section), dns.SiteNames(domain, spec.Domains), catalog)
	if section.Email != nil {
		keepChoice(&sorted, catalog.Emails[section.Email.Provider])
	}
	data, err = spec.Filepath.ReadFile()
	if err != nil {
		err = NewErr(ErrImporting, spec.Filepath.ErrKV(), err)
		goto end
	}
	text, err = addRecords(string(data), domain, sorted)
	if err == nil {
		err = checkImport(text, spec, domain, len(section.Records)+len(sorted.Records))
	}
	if err != nil {
		err = NewErr(ErrImporting, spec.Filepath.ErrKV(), err)
		goto end
	}
	reportImport(args.Writer, sorted, left)
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: nothing written\n")
		goto end
	}
	if sorted.Email != nil || len(sorted.Records) > 0 {
		err = spec.Filepath.WriteFile([]byte(text), 0o644)
	}
	if err != nil {
		err = NewErr(ErrImporting, spec.Filepath.ErrKV(), err)
		goto end
	}
	args.Writer.Printf("Now run: %s dns check %s\n", ExeName, spec.Filepath.Base())
end:
	return err
}

// importDomain picks the domain a zone file is for.
func importDomain(spec *sitespec.Spec, asked string) (domain string, err error) {
	var domains []string
	var whole string

	domain = strings.ToLower(asked)
	if domain != "" {
		err = dns.CheckDomain(domain)
		goto end
	}
	domains = slices.Sorted(maps.Keys(spec.DNS))
	for _, h := range spec.Domains {
		whole = dns.WholeDomain(h)
		if len(spec.DNS) == 0 && whole != "" && !slices.Contains(domains, whole) {
			domains = append(domains, whole)
		}
	}
	if len(domains) != 1 {
		err = NewErr(ErrWhichDomain, "domains", strings.Join(domains, ", "))
		goto end
	}
	domain = domains[0]
end:
	return domain, err
}

// newRecords leaves out what the site file already has or drops.
func newRecords(records []dns.Record, setup *dns.Setup, section *dns.Section) (list []dns.Record) {
	for _, r := range records {
		known := slices.ContainsFunc(setup.Wants, func(w dns.Want) bool { return w.Same(r) }) ||
			slices.ContainsFunc(section.Dropped, func(m dns.Match) bool { return m.Matches(r) }) ||
			slices.ContainsFunc(list, r.Same)
		if !known {
			list = append(list, r)
		}
	}
	return list
}

// keepChoice leaves out the zone file's mail servers when the site file already
// says who runs the email, unless they are the ones that provider needs listed.
func keepChoice(sorted *dns.Sorted, chosen *dns.Page) {
	var asked bool

	asked = chosen != nil && slices.ContainsFunc(chosen.AskUser, func(a dns.Ask) bool { return a.Type == dns.MX })
	sorted.Email = nil
	sorted.Records = slices.DeleteFunc(sorted.Records, func(r dns.Record) (drop bool) {
		drop = r.Type == dns.MX && r.Name == dns.Apex && !(asked && chosen.Owns(r.Value))
		if drop {
			sorted.Covered = append(sorted.Covered, r)
		}
		return drop
	})
}

func reportImport(w cliutil.Writer, sorted dns.Sorted, left []string) {
	if sorted.Email != nil {
		w.Printf("added email: {provider: %s}\n", sorted.Email.Name)
	}
	for _, r := range sorted.Records {
		w.Printf("added %s %s %s\n", r.Name, r.Type, r.Content())
	}
	for _, r := range sorted.Covered {
		w.Printf("left out %s %s %s: email: decides that\n", r.Name, r.Type, r.Content())
	}
	for _, r := range sorted.Website {
		w.Printf("left out %s %s %s: it's where the website is today; set website: to its new host\n", r.Name, r.Type, r.Content())
	}
	for _, line := range left {
		w.Printf("warning: left out, because a site file can't hold it; add it in Cloudflare's dashboard if you need it: %s\n", line)
	}
}

// addRecords adds lines to the text of a site file, and changes no other
// line, so that comments stay where they are.
func addRecords(text, domain string, sorted dns.Sorted) (out string, err error) {
	var doc yaml.Node
	var sections, section, records *yaml.Node
	var lines, add []string
	var at, indent int

	err = yaml.Unmarshal([]byte(text), &doc)
	if err != nil {
		goto end
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		err = NewErr(ErrNotSiteFile)
		goto end
	}
	lines = strings.Split(strings.TrimRight(text, "\n"), "\n")
	_, sections = child(doc.Content[0], "dns")
	switch {
	case sections == nil:
		lines = append(lines, "", "dns:", "  "+domain+":")
		at, indent = len(lines), 4
	case isNull(sections):
		key, _ := child(doc.Content[0], "dns")
		lines = slices.Insert(lines, key.Line, "  "+domain+":")
		at, indent = key.Line+1, 4
	default:
		var key *yaml.Node
		key, section = child(sections, domain)
		if key == nil {
			key = sections.Content[0]
			lines = slices.Insert(lines, key.Line-1, strings.Repeat(" ", key.Column-1)+domain+":")
		}
		at, indent = key.Line, key.Column+1
	}
	if section != nil && section.Kind == yaml.MappingNode && len(section.Content) > 0 {
		indent = section.Content[0].Column - 1
	}
	if sections != nil && sections.Style&yaml.FlowStyle != 0 || section != nil && section.Style&yaml.FlowStyle != 0 {
		err = NewErr(ErrImporting, "reason", "write the dns section with one key per line, without { }")
		goto end
	}
	if section != nil {
		var key *yaml.Node
		key, records = child(section, "records")
		switch {
		case key == nil:
		case isNull(records):
			add = recordLines(sorted.Records, indent+2)
			lines = slices.Insert(lines, key.Line, add...)
			records = key
		case records.Style&yaml.FlowStyle != 0:
			err = NewErr(ErrImporting, "reason", "write records: with one record per line, without [ ]")
			goto end
		default:
			add = recordLines(sorted.Records, records.Column-1)
			lines = slices.Insert(lines, lastLine(records), add...)
		}
	}
	add = nil
	if sorted.Email != nil {
		add = append(add, strings.Repeat(" ", indent)+"email: {provider: "+sorted.Email.Name+"}")
	}
	if records == nil && len(sorted.Records) > 0 {
		add = append(add, strings.Repeat(" ", indent)+"records:")
		add = append(add, recordLines(sorted.Records, indent+2)...)
	}
	lines = slices.Insert(lines, at, add...)
	out = strings.Join(lines, "\n") + "\n"
end:
	return out, err
}

func recordLines(records []dns.Record, indent int) (lines []string) {
	for _, r := range records {
		lines = append(lines, strings.Repeat(" ", indent)+r.Line())
	}
	return lines
}

// child finds a key in a mapping, and its value.
func child(m *yaml.Node, name string) (key, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content) && m.Kind == yaml.MappingNode; i += 2 {
		if strings.EqualFold(m.Content[i].Value, name) {
			key, value = m.Content[i], m.Content[i+1]
			break
		}
	}
	return key, value
}

func isNull(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Tag == "!!null"
}

// lastLine is the last line that a node takes up.
func lastLine(n *yaml.Node) (line int) {
	line = n.Line + strings.Count(n.Value, "\n")
	for _, c := range n.Content {
		line = max(line, lastLine(c))
	}
	return line
}

// checkImport makes sure that the new text says what it should before it
// replaces the user's file.
func checkImport(text string, old *sitespec.Spec, domain string, records int) (err error) {
	var spec *sitespec.Spec

	spec, err = sitespec.Parse([]byte(text), old.Filepath)
	if err != nil {
		goto end
	}
	if records > 0 && (spec.DNS[domain] == nil || len(spec.DNS[domain].Records) != records) {
		err = NewErr(ErrImporting, "reason", "the records didn't fit in; put the dns section in the form that the README shows")
	}
end:
	return err
}
