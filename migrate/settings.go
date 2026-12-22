// Package migrate converts loaded WordPress sites into a Hugo site: it plans
// every page, term, redirect and media file in memory, then writes the plan.
package migrate

import (
	"time"
)

// Redirect output formats beyond redirects.json and Hugo aliases.
const (
	NetlifyFormat    = "netlify"    // _redirects with query-string shortlink rules
	CloudflareFormat = "cloudflare" // _redirects without them; Cloudflare Pages can't match queries
	ApacheFormat     = "apache"     // .htaccess
	NginxFormat      = "nginx"      // include files: location blocks, plus maps for shortlinks
)

// RedirectFormats lists every format Settings.RedirectFormats accepts.
var RedirectFormats = []string{NetlifyFormat, CloudflareFormat, ApacheFormat, NginxFormat}

// Settings are the tool-wide choices from .valjean/config.json. Every path
// is relative to the Hugo site's root.
type Settings struct {
	PostsDir   string // where posts' page bundles go
	PagesDir   string // where pages' page bundles go
	ContentDir string // other post types, term pages and date archives
	StaticDir  string // media files
	DataDir    string // terms.json
	ReportsDir string // missing-media.txt and renamed-slugs.tsv

	RedirectsJSON       string
	NetlifyRedirects    string
	CloudflareRedirects string
	ApacheRedirects     string
	NginxRedirects      string
	// NginxMaps holds the shortlink maps, for the http block.
	NginxMaps       string
	RedirectFormats []string
	// OldURLs lists every URL the WordPress sites answered.
	OldURLs string

	// Comments writes approved comments to comments.json in each bundle.
	Comments bool
	// TermPages writes content/<taxonomy>/<term>/_index.md with the term's
	// display name.
	TermPages bool
	// DateArchives writes /YYYY/ and /YYYY/MM/ archive stubs; they need
	// matching "year" and "month" layouts in the theme.
	DateArchives bool
	// TermsJSON writes data/terms.json: taxonomy → slug → display name.
	TermsJSON bool
	// HugoPermalinks adds a permalinks rule to the Hugo config, when that is
	// safe, and drops url: from posts the rule gives the same URL.
	HugoPermalinks bool
	// NestedPages keeps child pages inside their parent's bundle, making the
	// parent a Hugo section; otherwise they go beside it.
	NestedPages bool

	// Download fetches media not found in a docroot from the live site.
	Download bool
	// Throttle is the pause between downloads.
	Throttle  time.Duration
	UserAgent string
	// FeaturedImage is FeaturedStatic or FeaturedBundle.
	FeaturedImage string

	// ReadBuffer is how many bytes of a dump to read at a time; 0 means
	// wpsrc.DefaultReadBuffer and a negative number the whole file.
	ReadBuffer int64

	// FrontMatterPreset is a theme preset, one of Presets, or "".
	FrontMatterPreset string
	// FrontMatterRename renames fields: old name → new name.
	FrontMatterRename map[string]string
	// FrontMatterDrop leaves fields out.
	FrontMatterDrop []string
}

// Where a post's featured image goes.
const (
	// FeaturedStatic leaves it at its old path under the static directory.
	FeaturedStatic = "static"
	// FeaturedBundle also copies it into the post's bundle as cover.<ext>.
	FeaturedBundle = "bundle"
)

// DefaultSettings returns the defaults config.json starts from.
func DefaultSettings() Settings {
	return Settings{
		PostsDir:            "content/posts",
		PagesDir:            "content/pages",
		ContentDir:          "content",
		StaticDir:           "static",
		DataDir:             "data",
		ReportsDir:          ".valjean",
		RedirectsJSON:       "static/redirects.json",
		NetlifyRedirects:    "static/_redirects",
		CloudflareRedirects: "static/_redirects",
		ApacheRedirects:     "static/.htaccess",
		NginxRedirects:      ".valjean/nginx-redirects.conf",
		NginxMaps:           ".valjean/nginx-maps.conf",
		OldURLs:             ".valjean/old-urls.tsv",
		Comments:            true,
		TermPages:           true,
		HugoPermalinks:      true,
		Download:            true,
		Throttle:            time.Second,
		UserAgent:           "valjean (+https://github.com/newclarity/valjean)",
		FeaturedImage:       FeaturedStatic,
	}
}

// HasFormat reports whether a redirect format is turned on.
func (s Settings) HasFormat(format string) (ok bool) {
	for _, f := range s.RedirectFormats {
		if f == format {
			ok = true
			break
		}
	}
	return ok
}
