package dns

import (
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// NoEmail is the email provider of a domain that gets no mail.
const NoEmail = "none"

// The folders that provider pages are in.
const (
	HostKind  = "host"
	EmailKind = "email"
)

// Page is the YAML at the top of a provider's page. It says which records the
// provider needs.
type Page struct {
	// Name is what a site file calls the provider, and the page's file name.
	Name string `yaml:"name"`
	// Domain is the provider's own domain, which its sources must be on.
	Domain string `yaml:"domain"`
	// Sources are pages of the provider's documentation that give the records.
	Sources []string `yaml:"sources"`
	// Records are the records to create. A value may hold {account}.
	Records []Record `yaml:"records,omitempty"`
	// AskUser lists records whose values only the user can get.
	AskUser []Ask `yaml:"ask_user,omitempty"`
	// ProviderAdds picks records that the provider makes at Cloudflare itself,
	// so that Valjean leaves them alone.
	ProviderAdds []Match `yaml:"provider_adds,omitempty"`
	// BeforeSwitching is what the user has to do before changing nameservers.
	BeforeSwitching string `yaml:"before_switching,omitempty"`

	// Kind is the page's folder, host or email.
	Kind string `yaml:"-"`
	// Body is the page's text below the YAML, and Text the whole page.
	Body string `yaml:"-"`
	Text string `yaml:"-"`
}

// Ask is a record whose value the user has to get from the provider.
type Ask struct {
	Name string `yaml:"name"`
	Type string `yaml:"type"`
	// Note says what the value is and where to get it.
	Note string `yaml:"note"`
}

// OtherDomains holds the domains that a provider's records may point at
// besides its own. Only Valjean's maintainers add to it.
var OtherDomains = map[string][]string{
	"github-pages":             {"github.io"},
	"microsoft-365":            {"outlook.com"},
	"cloudflare-email-routing": {"cloudflare.net"},
}

// Catalog holds the supported hosts and email providers, by name.
type Catalog struct {
	Hosts  map[string]*Page
	Emails map[string]*Page
}

const pageMark = "---\n"

var rePageName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ParsePage reads a provider's page. Its path is its kind and name, such as
// email/google-workspace.md.
func ParsePage(name, text string) (page *Page, err error) {
	var front, body string
	var found bool
	var dec *yaml.Decoder
	var reason string

	page = &Page{}
	front, found = strings.CutPrefix(text, pageMark)
	if found {
		front, body, found = strings.Cut(front, "\n"+pageMark)
	}
	if !found {
		err = NewErr(ErrInvalidPage, "page", name, "reason", "it must start with YAML between two lines of ---")
		goto end
	}
	dec = yaml.NewDecoder(strings.NewReader(front))
	dec.KnownFields(true)
	err = dec.Decode(page)
	if err != nil {
		err = NewErr(ErrInvalidPage, "page", name, err)
		goto end
	}
	page.Kind, page.Text = path.Dir(name), text
	page.Body = strings.TrimSpace(body)
	for i, r := range page.Records {
		page.Records[i] = clean(r)
	}
	reason = page.mistake(name)
	if reason != "" {
		err = NewErr(ErrInvalidPage, "page", name, "reason", reason)
	}
end:
	return page, err
}

func (p *Page) mistake(name string) (reason string) {
	switch {
	case p.Kind != HostKind && p.Kind != EmailKind:
		reason = "it must be in host or email"
	case !rePageName.MatchString(p.Name) || path.Base(name) != p.Name+".md":
		reason = "name must be the file's name: lowercase letters, digits and dashes"
	case p.Kind == EmailKind && p.Name == NoEmail:
		reason = "none is for a domain that gets no mail"
	case CheckDomain(p.Domain) != nil:
		reason = "domain must be the provider's own, such as example.com"
	case len(p.Sources) == 0:
		reason = "sources must name the provider's documentation"
	case p.Body == "":
		reason = "it needs instructions below the YAML"
	case len(p.Records)+len(p.AskUser)+len(p.ProviderAdds) == 0:
		reason = "it lists no records"
	}
	if reason != "" {
		goto end
	}
	for _, r := range p.Records {
		reason = problemWith(p.fill(r, "account"), "example.com")
		if reason != "" {
			reason = r.Name + " " + r.Type + ": " + reason
			goto end
		}
	}
	for _, a := range p.AskUser {
		if a.Name == "" || a.Note == "" || !slices.Contains(Types, a.Type) {
			reason = "each record under ask_user needs a name, a type and a note"
			goto end
		}
	}
	for _, m := range p.ProviderAdds {
		if m.Name == "" || !slices.Contains(Types, m.Type) {
			reason = "each record under provider_adds needs a name and a type"
		}
	}
end:
	return reason
}

const accountMark = "{account}"

// NeedsAccount reports whether a record's value holds the account's name.
func (p *Page) NeedsAccount() bool {
	return slices.ContainsFunc(p.Records, func(r Record) bool { return strings.Contains(r.Value, accountMark) })
}

func (p *Page) fill(r Record, account string) Record {
	r.Value = strings.ReplaceAll(r.Value, accountMark, strings.ToLower(account))
	return r
}

// Owns reports whether a host name is the provider's.
func (p *Page) Owns(name string) bool {
	return slices.ContainsFunc(append([]string{p.Domain}, OtherDomains[p.Name]...), func(domain string) bool {
		name = host(name)
		return name == domain || strings.HasSuffix(name, "."+domain)
	})
}

// adds reports whether the provider makes a record at Cloudflare itself.
func (p *Page) adds(r Record) bool {
	return slices.ContainsFunc(p.ProviderAdds, func(m Match) bool { return m.Matches(r) && (r.Type != MX || p.Owns(r.Value)) })
}

// NewCatalog reads pages by their paths, such as host/github-pages.md.
func NewCatalog(pages map[string]string) (c *Catalog, err error) {
	var page *Page

	c = &Catalog{Hosts: map[string]*Page{}, Emails: map[string]*Page{}}
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		page, err = ParsePage(name, pages[name])
		if err != nil {
			goto end
		}
		c.kind(page.Kind)[page.Name] = page
	}
end:
	return c, err
}

// LoadCatalog reads every page in the host and email folders.
func LoadCatalog(files fs.FS) (c *Catalog, err error) {
	var names []string
	var data []byte
	var pages map[string]string

	pages = map[string]string{}
	names, err = fs.Glob(files, "*/*.md")
	if err != nil {
		goto end
	}
	for _, name := range names {
		data, err = fs.ReadFile(files, name)
		if err != nil {
			goto end
		}
		pages[name] = string(data)
	}
	c, err = NewCatalog(pages)
end:
	return c, err
}

func (c *Catalog) kind(kind string) (pages map[string]*Page) {
	pages = c.Emails
	if kind == HostKind {
		pages = c.Hosts
	}
	return pages
}

// Pages lists every page by its path, in order.
func (c *Catalog) Pages() (pages []*Page) {
	for _, kind := range []string{EmailKind, HostKind} {
		for _, name := range slices.Sorted(maps.Keys(c.kind(kind))) {
			pages = append(pages, c.kind(kind)[name])
		}
	}
	return pages
}

// Path is the page's file, such as email/google-workspace.md.
func (p *Page) Path() string {
	return p.Kind + "/" + p.Name + ".md"
}

// emailOf finds the provider that a domain's mail servers belong to, or nil.
func (c *Catalog) emailOf(records []Record) (page *Page) {
	for _, name := range slices.Sorted(maps.Keys(c.Emails)) {
		for _, r := range records {
			if r.Name == Apex && r.Type == MX && c.Emails[name].Owns(r.Value) {
				page = c.Emails[name]
				goto end
			}
		}
	}
end:
	return page
}

// names lists the names a site file can use, for messages.
func names(pages map[string]*Page, more ...string) string {
	return strings.Join(append(slices.Sorted(maps.Keys(pages)), more...), ", ")
}

// Lines describes every record the page is about, one per line.
func (p *Page) Lines() (lines []string) {
	for _, r := range p.Records {
		lines = append(lines, r.Name+" "+r.Type+" "+r.Content())
	}
	for _, a := range p.AskUser {
		lines = append(lines, a.Name+" "+a.Type+", which you look up: "+a.Note)
	}
	for _, m := range p.ProviderAdds {
		lines = append(lines, strings.TrimSpace(m.Name+" "+m.Type+" "+m.Value)+", which the provider adds")
	}
	return lines
}
