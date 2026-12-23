package valjean

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mikeschinkel/go-cfgstore"
	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/exthost"
	"github.com/newclarity/valjean/migrate"
)

var _ cliutil.Config = (*Config)(nil)

// Config is .valjean/config.json in the Hugo site, layered over
// ~/.config/valjean/config.json. It holds tool settings only; each WordPress
// site's choices live in that site's YAML file.
type Config struct {
	Paths       PathsConfig       `json:"paths"`
	Outputs     OutputsConfig     `json:"outputs"`
	Redirects   RedirectsConfig   `json:"redirects"`
	Media       MediaConfig       `json:"media"`
	FrontMatter FrontMatterConfig `json:"front_matter"`
	Dump        DumpConfig        `json:"dump"`
	Extensions  ExtensionsConfig  `json:"extensions"`
}

// ExtensionsConfig chooses among the extensions the user has installed. A site
// can't install one: a site's own config may come from someone else.
type ExtensionsConfig struct {
	// Enabled turns an extension off with false. One not listed is on.
	Enabled map[string]bool `json:"enabled"`
	// Order lists the extensions that convert shortcodes first, in order.
	Order []string `json:"order"`
}

// Settings returns the choices as exthost.Settings.
func (c ExtensionsConfig) Settings() exthost.Settings {
	return exthost.Settings{Enabled: c.Enabled, Order: c.Order}
}

// DumpConfig controls how database dumps are read.
type DumpConfig struct {
	// ReadBuffer is how much of a dump to read at a time, such as "256MB"
	// or "8GB", or "all" to read the whole file at once. Bigger is a little
	// faster and uses more memory.
	ReadBuffer string `json:"read_buffer"`
}

// FrontMatterConfig reshapes every converted page's front matter for the
// Hugo theme: the preset first, then renames, then drops.
type FrontMatterConfig struct {
	// Preset writes the featured image where a theme looks for it:
	// papermod (cover.image), stack (image), ananke (featured_image) or
	// blowfish (featureimage). Empty leaves only images:.
	Preset string `json:"preset"`
	// Rename maps a field valjean writes to the name your theme wants.
	Rename map[string]string `json:"rename"`
	// Drop lists fields to leave out.
	Drop []string `json:"drop"`
}

// PathsConfig holds every place valjean writes, relative to the Hugo site.
type PathsConfig struct {
	Posts               string `json:"posts"`
	Pages               string `json:"pages"`
	Content             string `json:"content"`
	Static              string `json:"static"`
	Data                string `json:"data"`
	Reports             string `json:"reports"`
	RedirectsJSON       string `json:"redirects_json"`
	NetlifyRedirects    string `json:"netlify_redirects"`
	CloudflareRedirects string `json:"cloudflare_redirects"`
	ApacheRedirects     string `json:"apache_redirects"`
	NginxRedirects      string `json:"nginx_redirects"`
	NginxMaps           string `json:"nginx_maps"`
	OldURLs             string `json:"old_urls"`
	// RedirectList is the list `valjean redirects build` writes, and Public
	// the site Hugo built, which the list is resolved against.
	RedirectList string `json:"redirect_list"`
	Public       string `json:"public"`
}

// OutputsConfig turns optional outputs on and off.
type OutputsConfig struct {
	Comments     bool `json:"comments"`
	TermPages    bool `json:"term_pages"`
	DateArchives bool `json:"date_archives"`
	TermsJSON    bool `json:"terms_json"`
	// HugoPermalinks adds a permalinks rule to hugo.toml or hugo.yaml when
	// that is safe, so posts need no url: field.
	HugoPermalinks bool `json:"hugo_permalinks"`
	// NestedPages keeps child pages inside their parent's folder, which makes
	// the parent a section rendered by the theme's list layout. Off, they go
	// beside it (about/team becomes about-team), keeping their URLs.
	NestedPages bool `json:"nested_pages"`
}

// RedirectsConfig chooses redirect formats beyond redirects.json and aliases.
type RedirectsConfig struct {
	// Formats lists any of netlify, cloudflare, apache and nginx; netlify and
	// cloudflare both write _redirects, so pick one.
	Formats []string `json:"formats"`
}

// MediaConfig controls media downloads.
type MediaConfig struct {
	Download bool `json:"download"`
	// Throttle is the pause between downloads, such as "1s" or "250ms".
	Throttle  string `json:"throttle"`
	UserAgent string `json:"user_agent"`
	// FeaturedImage is where a post's featured image goes: "static" leaves
	// it at its old path; "bundle" also copies it into the post's bundle as
	// cover.<ext>, so themes can resize it.
	FeaturedImage string `json:"featured_image"`
}

// Config marks Config as a cliutil.Config.
func (*Config) Config() {}

// RootConfig marks Config as a cfgstore.RootConfig.
func (*Config) RootConfig() {}

// ApplyDefaults fills every field from migrate.DefaultSettings.
func (c *Config) ApplyDefaults(cfgstore.DefaultsArgs) error {
	var s migrate.Settings

	s = migrate.DefaultSettings()
	c.Paths = PathsConfig{
		Posts:               s.PostsDir,
		Pages:               s.PagesDir,
		Content:             s.ContentDir,
		Static:              s.StaticDir,
		Data:                s.DataDir,
		Reports:             s.ReportsDir,
		RedirectsJSON:       s.RedirectsJSON,
		NetlifyRedirects:    s.NetlifyRedirects,
		CloudflareRedirects: s.CloudflareRedirects,
		ApacheRedirects:     s.ApacheRedirects,
		NginxRedirects:      s.NginxRedirects,
		NginxMaps:           s.NginxMaps,
		OldURLs:             s.OldURLs,
		RedirectList:        ".valjean/redirect-list.tsv",
		Public:              "public",
	}
	c.Outputs = OutputsConfig{
		Comments:       s.Comments,
		TermPages:      s.TermPages,
		DateArchives:   s.DateArchives,
		TermsJSON:      s.TermsJSON,
		HugoPermalinks: s.HugoPermalinks,
		NestedPages:    s.NestedPages,
	}
	c.Redirects = RedirectsConfig{Formats: []string{}}
	c.Media = MediaConfig{
		Download:      s.Download,
		Throttle:      s.Throttle.String(),
		UserAgent:     s.UserAgent,
		FeaturedImage: s.FeaturedImage,
	}
	c.Dump = DumpConfig{ReadBuffer: "256MB"}
	c.Extensions = ExtensionsConfig{Enabled: map[string]bool{}, Order: []string{}}
	c.FrontMatter = FrontMatterConfig{
		Preset: s.FrontMatterPreset,
		Rename: map[string]string{},
		Drop:   []string{},
	}
	return nil
}

// Normalize cleans paths and format names.
func (c *Config) Normalize(cfgstore.NormalizeArgs) error {
	for _, p := range c.pathFields() {
		*p = strings.Trim(strings.TrimSpace(*p), "/")
	}
	for i, f := range c.Redirects.Formats {
		c.Redirects.Formats[i] = strings.ToLower(strings.TrimSpace(f))
	}
	return nil
}

// Validate reports every bad value in one file.
func (c *Config) Validate(args cfgstore.ValidateArgs) (err error) {
	var errs []error
	var fp dt.Filepath

	fp = args.SourceFile
	for _, f := range c.Redirects.Formats {
		if !slices.Contains(migrate.RedirectFormats, f) {
			errs = append(errs, NewErr(ErrInvalidConfig, fp.ErrKV(), "redirects.formats", f,
				"allowed", strings.Join(migrate.RedirectFormats, ", ")))
		}
	}
	if slices.Contains(c.Redirects.Formats, migrate.NetlifyFormat) && slices.Contains(c.Redirects.Formats, migrate.CloudflareFormat) {
		errs = append(errs, NewErr(ErrInvalidConfig, fp.ErrKV(), "redirects.formats", "netlify, cloudflare",
			"reason", "both write _redirects; pick the one for your host"))
	}
	if c.Media.Throttle != "" {
		_, err = time.ParseDuration(c.Media.Throttle)
		if err != nil {
			errs = append(errs, NewErr(ErrInvalidConfig, fp.ErrKV(), "media.throttle", c.Media.Throttle, err))
		}
	}
	if c.Dump.ReadBuffer != "" {
		_, err = parseSize(c.Dump.ReadBuffer)
		if err != nil {
			errs = append(errs, NewErr(ErrInvalidConfig, fp.ErrKV(), "dump.read_buffer", c.Dump.ReadBuffer, err))
		}
	}
	if c.FrontMatter.Preset != "" && !slices.Contains(migrate.Presets, c.FrontMatter.Preset) {
		errs = append(errs, NewErr(ErrInvalidConfig, fp.ErrKV(), "front_matter.preset", c.FrontMatter.Preset, "reason", "must be one of "+strings.Join(migrate.Presets, ", ")))
	}
	for from, to := range c.FrontMatter.Rename {
		if from == "" || to == "" {
			errs = append(errs, NewErr(ErrInvalidConfig, fp.ErrKV(), "front_matter.rename", from+" → "+to, "reason", "names must not be empty"))
		}
	}
	switch c.Media.FeaturedImage {
	case "", migrate.FeaturedStatic, migrate.FeaturedBundle:
	default:
		errs = append(errs, NewErr(ErrInvalidConfig, fp.ErrKV(), "media.featured_image", c.Media.FeaturedImage, "reason", `must be "static" or "bundle"`))
	}
	for _, p := range c.pathFields() {
		if strings.Contains(*p, "..") {
			errs = append(errs, NewErr(ErrInvalidConfig, fp.ErrKV(), "path", *p, "reason", "must stay inside the Hugo site"))
		}
	}
	err = CombineErrs(errs)
	return err
}

// Merge decodes one layer's file over the config.
func (c *Config) Merge(args cfgstore.MergeArgs[*Config]) error {
	return args.Decode(c)
}

func (c *Config) pathFields() []*string {
	return []*string{
		&c.Paths.Posts, &c.Paths.Pages, &c.Paths.Content, &c.Paths.Static,
		&c.Paths.Data, &c.Paths.Reports, &c.Paths.RedirectsJSON,
		&c.Paths.NetlifyRedirects, &c.Paths.CloudflareRedirects, &c.Paths.ApacheRedirects,
		&c.Paths.NginxRedirects, &c.Paths.NginxMaps, &c.Paths.OldURLs,
		&c.Paths.RedirectList, &c.Paths.Public,
	}
}

// Settings returns the config as migrate.Settings.
func (c *Config) Settings() (s migrate.Settings, err error) {
	var throttle time.Duration
	var readBuffer int64

	if c.Media.Throttle != "" {
		throttle, err = time.ParseDuration(c.Media.Throttle)
		if err != nil {
			err = NewErr(ErrInvalidConfig, "media.throttle", c.Media.Throttle, err)
			goto end
		}
	}
	if c.Dump.ReadBuffer != "" {
		readBuffer, err = parseSize(c.Dump.ReadBuffer)
		if err != nil {
			err = NewErr(ErrInvalidConfig, "dump.read_buffer", c.Dump.ReadBuffer, err)
			goto end
		}
	}
	s = migrate.Settings{
		ReadBuffer:          readBuffer,
		PostsDir:            c.Paths.Posts,
		PagesDir:            c.Paths.Pages,
		ContentDir:          c.Paths.Content,
		StaticDir:           c.Paths.Static,
		DataDir:             c.Paths.Data,
		ReportsDir:          c.Paths.Reports,
		RedirectsJSON:       c.Paths.RedirectsJSON,
		NetlifyRedirects:    c.Paths.NetlifyRedirects,
		CloudflareRedirects: c.Paths.CloudflareRedirects,
		ApacheRedirects:     c.Paths.ApacheRedirects,
		NginxRedirects:      c.Paths.NginxRedirects,
		NginxMaps:           c.Paths.NginxMaps,
		OldURLs:             c.Paths.OldURLs,
		RedirectFormats:     c.Redirects.Formats,
		Comments:            c.Outputs.Comments,
		TermPages:           c.Outputs.TermPages,
		DateArchives:        c.Outputs.DateArchives,
		TermsJSON:           c.Outputs.TermsJSON,
		HugoPermalinks:      c.Outputs.HugoPermalinks,
		NestedPages:         c.Outputs.NestedPages,
		Download:            c.Media.Download,
		Throttle:            throttle,
		UserAgent:           c.Media.UserAgent,
		FeaturedImage:       c.Media.FeaturedImage,
		FrontMatterPreset:   c.FrontMatter.Preset,
		FrontMatterRename:   c.FrontMatter.Rename,
		FrontMatterDrop:     c.FrontMatter.Drop,
	}
end:
	return s, err
}

// LoadConfig is the app's cliutil.ConfigFunc: ~/.config/valjean/config.json
// with the Hugo site's .valjean/config.json over it.
func LoadConfig(args cliutil.ConfigArgs) (cfg cliutil.Config, err error) {
	var dir dt.DirPath
	var c *Config
	var flag cliutil.Flag
	var site string
	var ok bool

	flag, ok = args.Flags.Get(SiteFlagName)
	if ok {
		site, _ = flag.Value.(string)
	}
	dir, err = siteDir(site)
	if err != nil {
		err = NewErr(ErrInvalidSiteDir, "site", site, err)
		goto end
	}
	c, err = LoadSiteConfig(dir)
	if err != nil {
		goto end
	}
	cfg = c
end:
	return cfg, err
}

// LoadSiteConfig is LoadConfig for a program that already knows the site.
func LoadSiteConfig(dir dt.DirPath) (*Config, error) {
	var dp *cfgstore.DirsProvider

	dp = cfgstore.DefaultDirsProvider()
	dp.ProjectDirFunc = func() (dt.DirPath, error) {
		return dir, nil
	}
	return cfgstore.LoadDefaultConfig[Config, *Config](cfgstore.LoadConfigArgs{
		ConfigSlug:   ConfigSlug,
		ConfigFile:   ConfigFile,
		DirsProvider: dp,
	})
}

// reSize is a byte count with an optional unit: 512KB, 256MB, 8GB, 1048576.
var reSize = regexp.MustCompile(`(?i)^\s*(\d+)\s*(B|KB|MB|GB|TB)?\s*$`)

// sizeUnits are binary units, as RAM is counted.
var sizeUnits = map[string]int64{"": 1, "B": 1, "KB": 1 << 10, "MB": 1 << 20, "GB": 1 << 30, "TB": 1 << 40}

// parseSize reads a dump.read_buffer value: a size, or "all" (returned as
// -1) for the whole file at once.
func parseSize(v string) (n int64, err error) {
	var m []string

	if strings.EqualFold(strings.TrimSpace(v), "all") {
		n = -1
		goto end
	}
	m = reSize.FindStringSubmatch(v)
	if m == nil {
		err = NewErr(ErrInvalidSize, "reason", `use a size such as "256MB" or "8GB", or "all"`)
		goto end
	}
	n, err = strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		err = NewErr(ErrInvalidSize, err)
		goto end
	}
	n *= sizeUnits[strings.ToUpper(m[2])]
	if n < 1<<20 || n > 1<<40 {
		err = NewErr(ErrInvalidSize, "reason", "must be between 1MB and 1TB")
	}
end:
	return n, err
}
