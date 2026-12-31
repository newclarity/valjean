package providers

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/newclarity/valjean/services/dns"
)

const (
	maxPageSize = 8 << 10
	maxLineSize = 1000
)

var (
	reTag = regexp.MustCompile(`<[A-Za-z!/?]`)
	// reEntity is a character written so that a reader of the source misses it.
	reEntity = regexp.MustCompile(`&#?[A-Za-z0-9]+;`)
	// reReference is a link definition, which doesn't show on the page.
	reReference = regexp.MustCompile(`(?m)^\s*(>\s*)*\[[^\]]*\]:`)
	reCode      = regexp.MustCompile("(?m)`|~~~|^(\t| {4,})\\S|^\\s*[$%] ")
	reCommand   = regexp.MustCompile(`(?i)\b(curl|wget|sudo|bash|zsh|powershell|pwsh|cmd\.exe|npx|npm|pip3?|brew|apt-get|eval|chmod|rm -\w+|ssh|osascript|javascript:|data:)(\s|$)`)
	reLink      = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s)>\]"']*|\bwww\.[^\s)>\]"']+`)
	reTarget    = regexp.MustCompile(`\]\(\s*([^)\s]*)[^)]*\)`)
	// reBareHost is a host name in the text that isn't written as a link.
	reBareHost = regexp.MustCompile(`(?i)\b([a-z0-9-]+\.)+[a-z]{2,}\b`)
	reSPFPart  = regexp.MustCompile(`^(include:(\S+)|[~?-]all)$`)
)

// CheckPage checks a page without looking anything up: its records stay with
// the provider, and its text is plain. Agents follow these pages, so nothing in
// one may be hidden from a person who reads it.
func CheckPage(page *dns.Page) error {
	var errs []error

	add := func(reason, what string) {
		errs = append(errs, NewErr(ErrPage, "page", page.Path(), "reason", reason, "found", what))
	}
	for _, source := range page.Sources {
		if !onDomain(source, page.Domain) {
			add("each source must be an https address on the provider's domain", source)
		}
	}
	for _, r := range page.Records {
		checkRecord(page, r, add)
	}
	checkText(page, add)
	return CombineErrs(errs)
}

// onDomain reports whether an address is an https one on a domain.
func onDomain(address, domain string) (ok bool) {
	var u *url.URL
	var err error

	u, err = url.Parse(address)
	if err != nil {
		goto end
	}
	ok = u.Scheme == "https" && u.User == nil && u.Port() == "" &&
		(u.Hostname() == domain || strings.HasSuffix(u.Hostname(), "."+domain))
end:
	return ok
}

func checkRecord(page *dns.Page, r dns.Record, add func(reason, what string)) {
	var host string

	host = strings.ReplaceAll(r.Value, "{account}", "account")
	switch r.Type {
	case dns.A, dns.AAAA:
		// Only the provider's documentation can tell whose an address is.
		if page.Kind != dns.HostKind {
			add("an email provider's page can't have an address record", r.Value)
		}
	case dns.CNAME, dns.MX, dns.NS:
		if !page.Owns(host) {
			add("records must stay on the provider's domain; a maintainer can allow another", r.Value)
		}
	case dns.TXT:
		checkSPF(page, r, add)
	default:
		add("a page can't have a record of this type", r.Type)
	}
	if strings.HasPrefix(r.Name, "*") {
		add("a page can't have a record for every name", r.Name)
	}
}

func checkSPF(page *dns.Page, r dns.Record, add func(reason, what string)) {
	var parts, m []string

	parts = strings.Fields(r.Value)
	if !r.IsSPF() || parts[0] != "v=spf1" {
		add("the only text record a page can have is SPF; list others under ask_user", r.Value)
		return
	}
	for _, part := range parts[1:] {
		m = reSPFPart.FindStringSubmatch(part)
		if m == nil || m[2] != "" && !page.Owns(m[2]) {
			add("SPF can only include the provider's domain and end with ~all or -all", part)
		}
	}
}

func checkText(page *dns.Page, add func(reason, what string)) {
	var front, visible string
	var texts []string

	if len(page.Text) > maxPageSize {
		add("the page is too long", page.Path())
	}
	for _, r := range page.Text {
		if r != '\n' && (!unicode.IsPrint(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r)) {
			add("the page has a character that doesn't show", strings.Trim(strings.ToUpper(url.QueryEscape(string(r))), "+"))
			break
		}
	}
	for line := range strings.Lines(page.Text) {
		if len(line) > maxLineSize || strings.Contains(strings.TrimSpace(line), "     ") {
			add("a line is too long, or has a gap that could hide text", line[:min(len(line), 60)])
		}
	}
	if strings.Contains(page.Text, "\n\n\n") {
		add("the page has a gap that could hide text", "empty lines")
	}
	// GitHub shows the YAML as a table, without its comments.
	front = strings.TrimSuffix(page.Text, page.Body+"\n")
	for line := range strings.Lines(front) {
		if strings.HasPrefix(strings.TrimSpace(line), "#") || strings.Contains(line, " #") {
			add("the YAML can't have comments", strings.TrimSpace(line))
		}
	}
	texts = []string{page.Body, page.BeforeSwitching}
	for _, a := range page.AskUser {
		texts = append(texts, a.Name, a.Note)
	}
	visible = strings.Join(texts, "\n")
	for _, rule := range []struct {
		re     *regexp.Regexp
		reason string
	}{
		{reTag, "the text can't have HTML"},
		{reEntity, "the text can't have HTML entities"},
		{reReference, "the text can't have link definitions, which don't show"},
		{reCode, "the text can't have code"},
		{reCommand, "the text can't have commands"},
	} {
		if rule.re.MatchString(visible) {
			add(rule.reason, strings.TrimSpace(rule.re.FindString(visible)))
		}
	}
	checkLinks(page, visible, add)
}

func checkLinks(page *dns.Page, text string, add func(reason, what string)) {
	var target string

	if strings.Contains(text, "![") {
		add("the text can't have pictures", "![")
	}
	for _, m := range reTarget.FindAllStringSubmatch(text, -1) {
		target = strings.Trim(m[1], "<>")
		if !onDomain(target, page.Domain) {
			add("links must be https addresses on the provider's domain", target)
		}
	}
	for _, link := range reLink.FindAllString(text, -1) {
		if !onDomain(strings.TrimRight(link, ".,;:"), page.Domain) {
			add("links must be https addresses on the provider's domain", link)
		}
	}
	for _, name := range reBareHost.FindAllString(text, -1) {
		name = strings.ToLower(name)
		if dns.WholeDomain(name) != "" && !page.Owns(name) && !strings.HasSuffix(name, "example.com") {
			add("the text can name only hosts on the provider's domain", name)
		}
	}
}

// CheckNew checks a contributed page against the pages there already.
func CheckNew(page *dns.Page, existing *dns.Catalog) error {
	var errs []error

	errs = append(errs, CheckPage(page))
	for _, other := range existing.Pages() {
		if other.Path() == page.Path() {
			if other.Domain != page.Domain {
				errs = append(errs, NewErr(ErrDomainChanged, "page", page.Path(), "was", other.Domain, "now", page.Domain))
			}
			continue
		}
		if imitates(page.Name, other.Name) {
			errs = append(errs, NewErr(ErrImitates, "name", page.Name, "existing", other.Name))
		}
		if page.Domain != other.Domain && imitates(page.Domain, other.Domain) {
			errs = append(errs, NewErr(ErrImitates, "domain", page.Domain, "existing", other.Domain))
		}
	}
	return CombineErrs(errs)
}

// lookalikes are written the same to a hurried eye.
var lookalikes = strings.NewReplacer("0", "o", "1", "l", "i", "l", "3", "e", "5", "s", "rn", "m", "vv", "w", "-", "", ".", "")

// imitates reports whether two names could be taken for each other: one holds
// the other, or they differ by a letter or two.
func imitates(a, b string) bool {
	var allowed int

	a, b = lookalikes.Replace(strings.ToLower(a)), lookalikes.Replace(strings.ToLower(b))
	if strings.Contains(a, b) || strings.Contains(b, a) && len(a) > 3 {
		return true
	}
	allowed = 1
	if min(len(a), len(b)) >= 8 {
		allowed = 2
	}
	return distance(a, b) <= allowed
}

// distance counts the letters to add, remove or change to turn a into b.
func distance(a, b string) int {
	var row, last []int

	row = make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		last = slices.Clone(row)
		row[0] = i + 1
		for j := range len(b) {
			row[j+1] = min(last[j+1]+1, row[j]+1)
			if a[i] == b[j] {
				row[j+1] = min(row[j+1], last[j])
				continue
			}
			row[j+1] = min(row[j+1], last[j]+1)
		}
	}
	return row[len(b)]
}

// FileChange is one file of a pull request.
type FileChange struct {
	// Status is Git's letter: A for added, M for modified and so on.
	Status string
	// Mode is the file's new mode, such as 100644.
	Mode string
	Path string
}

// folder is where the pages are in the repository.
const folder = "providers/"

// PageOf picks the one page that a pull request changes. It is "" for a pull
// request that has nothing to do with providers.
func PageOf(changes []FileChange) (name string, err error) {
	var pages int

	for _, c := range changes {
		if strings.HasPrefix(c.Path, folder) {
			pages++
		}
	}
	if pages == 0 {
		goto end
	}
	name = strings.TrimPrefix(changes[0].Path, folder)
	switch {
	case len(changes) != 1:
		err = NewErr(ErrOneFile, "files", len(changes))
	case path.Ext(name) != ".md" || strings.Count(name, "/") != 1:
		err = NewErr(ErrOneFile, "reason", "it isn't a provider page", "file", changes[0].Path)
	case changes[0].Status != "A" && changes[0].Status != "M":
		err = NewErr(ErrOneFile, "reason", "only a maintainer can remove or rename a page", "file", changes[0].Path)
	case changes[0].Mode != "100644":
		err = NewErr(ErrOneFile, "reason", "it must be a plain file", "file", changes[0].Path)
	}
end:
	return name, err
}
