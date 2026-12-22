// Package services describes how the services in front of a static site
// should be set up, compares that with what is live, and plans the changes.
// Each company's API is behind a Provider. The package knows nothing about
// where the site came from.
package services

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/mikeschinkel/go-dt"
)

const (
	// DefaultHost serves the static HTML.
	DefaultHost = "github-pages"
	// DefaultDNS answers for the domain, and redirects old URLs.
	DefaultDNS = "cloudflare"
	// DefaultAnalytics counts visits.
	DefaultAnalytics = "cloudflare"
)

// Config is how a site's services should be set up.
type Config struct {
	// Domain is the site's main domain, without www.
	Domain string `json:"domain"`
	// SettingsDir is a folder in ~/.config for secrets, which never go in
	// this file.
	SettingsDir string `json:"settings_dir"`
	// Host and Analytics have one provider each so far, and nothing is set up
	// there yet.
	Host      Role `json:"host"`
	DNS       Role `json:"dns"`
	Analytics Role `json:"analytics"`

	BulkRedirects     *BulkRedirects     `json:"bulk_redirects"`
	WildcardRedirects []WildcardRedirect `json:"wildcard_redirects"`
	// RemoveRedirects holds the refs of wildcard redirects to take down.
	// Dropping one from WildcardRedirects only stops managing it.
	RemoveRedirects []string `json:"remove_redirects"`

	// Settings holds each provider's own section, by provider name.
	Settings map[string]json.RawMessage `json:"-"`
	Filepath dt.Filepath                `json:"-"`
}

// Role is one of the jobs a provider does for the site.
type Role struct {
	Provider string `json:"provider"`
}

// BulkRedirects sends exact old paths to their new pages.
type BulkRedirects struct {
	// List names the list at the provider.
	List string `json:"list"`
	// Ref identifies the rule that turns the list on; default the list's name.
	Ref string `json:"ref"`
	// File is a TSV file of old paths and targets, relative to the config.
	File string `json:"file"`
	// LiveChecks are regular expressions. After an apply, the first old path
	// that matches each is requested from the live site.
	LiveChecks []string `json:"live_checks"`

	Redirects []Redirect `json:"-"`
}

// WildcardRedirect sends every path that matches a pattern to one page.
type WildcardRedirect struct {
	// Ref identifies the rule at the provider.
	Ref         string `json:"ref"`
	Description string `json:"description"`
	// Path is one pattern or several, where * is any characters.
	Path Patterns `json:"path"`
	// Except holds exact paths to leave alone.
	Except []string `json:"except"`
	Target string   `json:"target"`
	// SameHost keeps the host name the visitor used, such as www or another
	// subdomain, instead of going to Domain.
	SameHost bool `json:"same_host"`
	// LiveCheck is a path to request from the live site after an apply.
	LiveCheck string `json:"live_check"`
}

// Patterns is a JSON string or a list of them.
type Patterns []string

// UnmarshalJSON reads one pattern or a list.
func (p *Patterns) UnmarshalJSON(data []byte) (err error) {
	var one string

	if len(data) > 0 && data[0] == '[' {
		err = json.Unmarshal(data, (*[]string)(p))
		goto end
	}
	err = json.Unmarshal(data, &one)
	if err != nil {
		goto end
	}
	*p = Patterns{one}
end:
	return err
}

// Load reads a config, and the redirect list it names, and checks both.
func Load(fp dt.Filepath) (cfg *Config, err error) {
	var data []byte

	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingConfig, fp.ErrKV(), err)
		goto end
	}
	cfg, err = parse(data)
	if err != nil {
		err = WithErr(err, fp.ErrKV())
		goto end
	}
	cfg.Filepath = fp
	err = cfg.validate()
	if err != nil {
		err = WithErr(err, fp.ErrKV())
		goto end
	}
	if cfg.BulkRedirects != nil {
		err = cfg.BulkRedirects.load(fp.Dir())
	}
end:
	return cfg, err
}

// parse decodes a config, setting aside the sections named after its
// providers. It fails on any key it doesn't know.
func parse(data []byte) (cfg *Config, err error) {
	var keys map[string]json.RawMessage
	var roles Config
	var section json.RawMessage
	var found bool
	var dec *json.Decoder

	err = json.Unmarshal(data, &keys)
	if err != nil {
		err = NewErr(ErrInvalidConfig, err)
		goto end
	}
	err = json.Unmarshal(data, &roles)
	if err != nil {
		err = NewErr(ErrInvalidConfig, err)
		goto end
	}
	roles.applyDefaults()
	cfg = &Config{Settings: map[string]json.RawMessage{}}
	for _, name := range []string{roles.Host.Provider, roles.DNS.Provider, roles.Analytics.Provider} {
		section, found = keys[name]
		if found {
			cfg.Settings[name] = section
			delete(keys, name)
		}
	}
	data, err = json.Marshal(keys)
	if err != nil {
		err = NewErr(ErrInvalidConfig, err)
		goto end
	}
	dec = json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	err = dec.Decode(cfg)
	if err != nil {
		err = NewErr(ErrInvalidConfig, err)
		goto end
	}
	cfg.applyDefaults()
end:
	return cfg, err
}

func (c *Config) applyDefaults() {
	if c.Host.Provider == "" {
		c.Host.Provider = DefaultHost
	}
	if c.DNS.Provider == "" {
		c.DNS.Provider = DefaultDNS
	}
	if c.Analytics.Provider == "" {
		c.Analytics.Provider = DefaultAnalytics
	}
	if c.BulkRedirects != nil && c.BulkRedirects.Ref == "" {
		c.BulkRedirects.Ref = c.BulkRedirects.List
	}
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
	if c.SettingsDir != "" {
		errs = append(errs, checkValue("settings_dir", c.SettingsDir, reFolder, "want the name of a folder in ~/.config"))
	}
	if c.Host.Provider != DefaultHost {
		errs = append(errs, unknownProvider("host", c.Host.Provider, []string{DefaultHost}))
	}
	if c.Analytics.Provider != DefaultAnalytics {
		errs = append(errs, unknownProvider("analytics", c.Analytics.Provider, []string{DefaultAnalytics}))
	}
	if c.BulkRedirects == nil && len(c.WildcardRedirects) == 0 && len(c.RemoveRedirects) == 0 {
		errs = append(errs, NewErr(ErrMissingKey, "key", "bulk_redirects or wildcard_redirects"))
	}
	if c.BulkRedirects != nil {
		errs = append(errs,
			checkValue("bulk_redirects.list", c.BulkRedirects.List, nil, ""),
			checkValue("bulk_redirects.file", c.BulkRedirects.File, nil, ""),
		)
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
