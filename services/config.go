// Package services describes how the services in front of a static site
// should be set up, compares that with what is live, and plans the changes.
// Each company's API is behind a Provider. The package knows nothing about
// where the site came from.
package services

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/services/dns"
	"gopkg.in/yaml.v3"
)

const (
	// DefaultHost serves the static HTML.
	DefaultHost = "github-pages"
	// DefaultDNS answers for the domain, and redirects old URLs.
	DefaultDNS = "cloudflare"
	// DefaultAnalytics counts visits.
	DefaultAnalytics = "cloudflare"
	// DefaultConfigDir is the folder in ~/.config that holds secrets.
	DefaultConfigDir = "valjean"
)

// Config is how a site's services should be set up: the services: part of a
// site file, with what the rest of the file adds to it.
type Config struct {
	// Domain is the site's main domain, without www. The default is the first
	// of the site file's domains.
	Domain string `yaml:"domain,omitempty"`
	// ConfigDir is a folder in ~/.config for secrets, which never go in the
	// site file. The default is valjean.
	ConfigDir string `yaml:"config_dir,omitempty"`
	// Host and Analytics have one provider each so far, and nothing is set up
	// there yet.
	Host      Role `yaml:"host,omitempty"`
	DNS       Role `yaml:"dns,omitempty"`
	Analytics Role `yaml:"analytics,omitempty"`
	// Cloudflare holds that provider's own settings, such as plan: pro.
	Cloudflare map[string]any `yaml:"cloudflare,omitempty"`

	BulkRedirects     *BulkRedirects     `yaml:"bulk_redirects,omitempty"`
	WildcardRedirects []WildcardRedirect `yaml:"wildcard_redirects,omitempty"`
	// RemoveRedirects holds the refs of wildcard redirects to take down.
	// Dropping one from WildcardRedirects only stops managing it.
	RemoveRedirects []string `yaml:"remove_redirects,omitempty"`

	// Zones holds the records of each domain in the site file's dns: part.
	Zones    []*dns.Setup `yaml:"-"`
	Filepath dt.Filepath  `yaml:"-"`
}

// Role is one of the jobs a provider does for the site.
type Role struct {
	Provider string `yaml:"provider"`
}

// BulkRedirects sends exact old paths to their new pages.
type BulkRedirects struct {
	// List names the list at the provider. The default is made from the domain.
	// After a change of name the old list stays there.
	List string `yaml:"list,omitempty"`
	// Ref identifies the rule that turns the list on; default the list's name.
	Ref string `yaml:"ref,omitempty"`
	// File is a TSV file of old paths and targets, relative to the site file.
	File string `yaml:"file"`
	// LiveChecks are regular expressions. After an apply, the first old path
	// that matches each is requested from the live site.
	LiveChecks []string `yaml:"live_checks,omitempty"`

	Redirects []Redirect `yaml:"-"`
}

// WildcardRedirect sends every path that matches a pattern to one page.
type WildcardRedirect struct {
	// Ref identifies the rule at the provider.
	Ref         string `yaml:"ref,omitempty"`
	Description string `yaml:"description"`
	// Path is one pattern or several, where * is any characters.
	Path Patterns `yaml:"path"`
	// Except holds exact paths to leave alone.
	Except []string `yaml:"except,omitempty"`
	Target string   `yaml:"target"`
	// SameHost keeps the host name the visitor used, such as www or another
	// subdomain, instead of going to Domain.
	SameHost bool `yaml:"same_host,omitempty"`
	// LiveCheck is a path to request from the live site after an apply.
	LiveCheck string `yaml:"live_check,omitempty"`
}

// Patterns is one string or a list of them.
type Patterns []string

// UnmarshalYAML reads one pattern or a list.
func (p *Patterns) UnmarshalYAML(node *yaml.Node) (err error) {
	var one string

	if node.Kind == yaml.SequenceNode {
		err = node.Decode((*[]string)(p))
		goto end
	}
	err = node.Decode(&one)
	if err != nil {
		goto end
	}
	*p = Patterns{one}
end:
	return err
}

// SetupArgs is what a site file says about its services.
type SetupArgs struct {
	// Filepath is the site file.
	Filepath dt.Filepath
	// Config is its services: part, or nil.
	Config *Config
	// Sections is its dns: part, by domain.
	Sections map[string]*dns.Section
	// Hosts are the host names in its domains: list.
	Hosts []string
	// Catalog holds the hosts and email providers that dns: can name.
	Catalog *dns.Catalog
}

// Setup fills in the defaults, reads the redirect list and checks everything.
func Setup(args SetupArgs) (cfg *Config, err error) {
	var setup *dns.Setup
	var section *dns.Section
	var report *dns.Report
	var errs []error

	cfg = &Config{}
	if args.Config != nil {
		*cfg = *args.Config
	}
	cfg.Filepath = args.Filepath
	cfg.applyDefaults(args.Hosts)
	for _, domain := range slices.Sorted(maps.Keys(args.Sections)) {
		section = args.Sections[domain]
		if section == nil {
			section = &dns.Section{}
		}
		setup, report = section.Setup(strings.ToLower(domain), args.Catalog)
		errs = append(errs, report.Err(domain))
		cfg.Zones = append(cfg.Zones, setup)
	}
	errs = append(errs, cfg.validate())
	err = CombineErrs(errs)
	if err != nil {
		err = WithErr(err, args.Filepath.ErrKV())
		goto end
	}
	if cfg.BulkRedirects != nil {
		err = cfg.BulkRedirects.load(args.Filepath.Dir())
	}
end:
	return cfg, err
}

func (c *Config) applyDefaults(hosts []string) {
	var bulk BulkRedirects

	if c.Domain == "" && len(hosts) > 0 {
		c.Domain = strings.TrimPrefix(hosts[0], "www.")
	}
	if c.ConfigDir == "" {
		c.ConfigDir = DefaultConfigDir
	}
	if c.Host.Provider == "" {
		c.Host.Provider = DefaultHost
	}
	if c.DNS.Provider == "" {
		c.DNS.Provider = DefaultDNS
	}
	if c.Analytics.Provider == "" {
		c.Analytics.Provider = DefaultAnalytics
	}
	if c.BulkRedirects == nil {
		return
	}
	bulk = *c.BulkRedirects
	if bulk.List == "" {
		bulk.List = listName(c.Domain)
	}
	if bulk.Ref == "" {
		bulk.Ref = bulk.List
	}
	c.BulkRedirects = &bulk
}

// maxListName is the longest name Cloudflare allows a list.
const maxListName = 50

// listName makes a redirect list's name from a domain: example_com_old_urls.
// No two domains get the same one, since they would replace each other's
// redirects. That is why a dash becomes two underscores.
func listName(domain string) (name string) {
	var sum string

	name = strings.NewReplacer("-", "__", ".", "_").Replace(domain) + "_old_urls"
	if len(name) > maxListName {
		sum = fmt.Sprintf("_%x", sha256.Sum256([]byte(domain)))[:9]
		name = name[:maxListName-len(sum)] + sum
	}
	return name
}

// settings are the DNS provider's own, as JSON.
func (c *Config) settings() (data json.RawMessage, err error) {
	if c.Cloudflare != nil && c.DNS.Provider == DefaultDNS {
		data, err = json.Marshal(c.Cloudflare)
	}
	return data, err
}

// HasRedirects reports whether the config sets up any redirects.
func (c *Config) HasRedirects() bool {
	return c.BulkRedirects != nil || len(c.WildcardRedirects)+len(c.RemoveRedirects) > 0
}

var (
	reDomain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9-]*[a-z0-9]$`)
	// reFolder is one folder name, so secrets can't be read from elsewhere.
	reFolder = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)
	// rePath and rePattern leave out what would end a quoted string in a rule
	// or never match a URL's path.
	rePath    = regexp.MustCompile(`^/[^\s"\\?#*]*$`)
	rePattern = regexp.MustCompile(`^[/*][^\s"\\?#]*$`)
	// reTarget is a path or a full URL.
	reTarget = regexp.MustCompile(`^(/|https?://[^/\s"\\]+)[^\s"\\]*$`)
)

// validate reports every problem in the config at once.
func (c *Config) validate() error {
	var errs []error
	var seen map[string]bool

	errs = append(errs, checkValue("domain", c.Domain, reDomain, "want a lowercase domain such as example.com"))
	errs = append(errs, checkValue("config_dir", c.ConfigDir, reFolder, "want the name of a folder in ~/.config"))
	if c.Host.Provider != DefaultHost {
		errs = append(errs, unknownProvider("host", c.Host.Provider, []string{DefaultHost}))
	}
	if c.Analytics.Provider != DefaultAnalytics {
		errs = append(errs, unknownProvider("analytics", c.Analytics.Provider, []string{DefaultAnalytics}))
	}
	if !c.HasRedirects() && len(c.Zones) == 0 {
		errs = append(errs, NewErr(ErrMissingKey, "key", "dns, services.bulk_redirects or services.wildcard_redirects"))
	}
	if c.BulkRedirects != nil {
		errs = append(errs, checkValue("bulk_redirects.file", c.BulkRedirects.File, nil, ""))
	}
	seen = map[string]bool{}
	for i, w := range c.WildcardRedirects {
		errs = append(errs, w.validate("wildcard_redirects["+strconv.Itoa(i)+"]")...)
		if seen[w.Ref] {
			errs = append(errs, invalid("wildcard_redirects["+strconv.Itoa(i)+"].ref", w.Ref, "two redirects have this ref"))
		}
		seen[w.Ref] = true
	}
	for i, ref := range c.RemoveRedirects {
		errs = append(errs, checkValue("remove_redirects["+strconv.Itoa(i)+"]", ref, nil, ""))
		if seen[ref] {
			errs = append(errs, invalid("remove_redirects["+strconv.Itoa(i)+"]", ref, "wildcard_redirects has this ref too"))
		}
	}
	return CombineErrs(errs)
}

func (w WildcardRedirect) validate(key string) (errs []error) {
	errs = append(errs,
		checkValue(key+".ref", w.Ref, nil, ""),
		checkValue(key+".description", w.Description, nil, ""),
		checkValue(key+".target", w.Target, reTarget, "want a path or a full URL"),
	)
	if len(w.Path) == 0 {
		errs = append(errs, NewErr(ErrMissingKey, "key", key+".path"))
	}
	for _, p := range w.Path {
		errs = append(errs, checkValue(key+".path", p, rePattern, "want a path that starts with / or *, without quotes or spaces"))
	}
	for _, p := range w.Except {
		errs = append(errs, checkValue(key+".except", p, rePath, "want an exact path that starts with /"))
	}
	if strings.Contains(w.Target, "${") {
		errs = append(errs, invalid(key+".target", w.Target, "a target can't use parts of the old path"))
	}
	if w.SameHost && !strings.HasPrefix(w.Target, "/") {
		errs = append(errs, invalid(key+".target", w.Target, "same_host needs a path, not a full URL"))
	}
	if w.LiveCheck != "" {
		errs = append(errs, checkValue(key+".live_check", w.LiveCheck, rePath, "want an exact path that starts with /"))
	}
	return errs
}

// checkValue fails when a required value is empty or doesn't match re.
func checkValue(key, value string, re *regexp.Regexp, reason string) (err error) {
	switch {
	case value == "":
		err = NewErr(ErrMissingKey, "key", key)
	case re != nil && !re.MatchString(value):
		err = invalid(key, value, reason)
	}
	return err
}

func invalid(key, value, reason string) error {
	return NewErr(ErrInvalidValue, "key", key, "value", value, "reason", reason)
}

// URL makes a target absolute, on the main domain unless it names another.
func (c *Config) URL(target string) string {
	if strings.HasPrefix(target, "/") {
		target = "https://" + c.Domain + target
	}
	return target
}
