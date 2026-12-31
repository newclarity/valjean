package migrate

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/newclarity/valjean/wpsrc"
)

// hosts recognizes links to any of the converted sites.
type hosts struct {
	re *regexp.Regexp
}

// newHosts builds a matcher for the given domains, with or without www.
func newHosts(domains []string) (h *hosts, err error) {
	var parts []string
	var d string

	for _, d = range domains {
		d = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), "www.")
		if d == "" {
			continue
		}
		parts = append(parts, regexp.QuoteMeta(d))
	}
	h = &hosts{}
	if len(parts) == 0 {
		goto end
	}
	h.re, err = regexp.Compile(`(?i)^(?:https?:)?//(?:www\.)?(?:` + strings.Join(parts, "|") + `)(?::\d+)?(/[^\s"']*)?$`)
	if err != nil {
		err = NewErr(ErrInvalidDomains, "domains", strings.Join(domains, ", "), err)
	}
end:
	return h, err
}

// localPath returns the path of a link to one of the sites, "/" for a bare
// host, or "" when the link points elsewhere.
func (h *hosts) localPath(u string) (p string) {
	var m []string

	if h.re == nil {
		goto end
	}
	m = h.re.FindStringSubmatch(strings.TrimSpace(u))
	if m == nil {
		goto end
	}
	p = m[1]
	if p == "" {
		p = "/"
	}
end:
	return p
}

// splitSuffix splits "/a/b/?x=1#y" into "/a/b/" and "?x=1#y".
func splitSuffix(u string) (p, suffix string) {
	var i int

	p = u
	i = strings.IndexAny(u, "?#")
	if i < 0 {
		goto end
	}
	p, suffix = u[:i], u[i:]
end:
	return p, suffix
}

// pathKey is how paths are compared: lowercase with a trailing slash unless
// the last segment looks like a file.
func pathKey(p string) (k string) {
	k = strings.ToLower(p)
	if k == "" {
		goto end
	}
	if strings.Contains(k[strings.LastIndex(k, "/"):], ".") {
		goto end
	}
	if !strings.HasSuffix(k, "/") {
		k += "/"
	}
end:
	return k
}

// ---------------------------------------------------------------- permalinks

const fallbackPermalink = "/%year%/%postname%/"

var reTitleChars = regexp.MustCompile(`[^a-z0-9]+`)

// permalink computes a post's WordPress path from the site's permalink
// structure, for posts the WXR export did not record a link for.
func permalink(site *wpsrc.Site, post *wpsrc.Post) (p string) {
	var structure string
	var t time.Time
	var err error
	var r *strings.Replacer

	if post.Type == wpsrc.PageType {
		p = pagePath(site, post)
		goto end
	}
	if post.Type != wpsrc.PostType {
		p = customPath(site, post)
		goto end
	}
	structure = site.Options[wpsrc.PermalinkOption]
	if structure == "" || strings.Contains(structure, "?") {
		structure = fallbackPermalink
	}
	t, err = time.Parse(wpDateLayout, post.Date)
	if err != nil {
		t = time.Time{}
	}
	r = strings.NewReplacer(
		"%year%", t.Format("2006"),
		"%monthnum%", t.Format("01"),
		"%day%", t.Format("02"),
		"%hour%", t.Format("15"),
		"%minute%", t.Format("04"),
		"%second%", t.Format("05"),
		"%post_id%", strconv.Itoa(post.ID),
		"%postname%", postSlug(post),
		"%pagename%", postSlug(post),
		"%category%", firstCategory(post),
		"%author%", "author",
	)
	p = r.Replace(structure)
	p = "/" + strings.Trim(strings.ReplaceAll(p, "//", "/"), "/") + "/"
end:
	return p
}

// customPath is the path of a post of a custom post type: what the site's
// rewrite rules say, or else WordPress's default for the type.
func customPath(site *wpsrc.Site, post *wpsrc.Post) (p string) {
	var tr wpsrc.TypeRewrite
	var parent *wpsrc.Post
	var base string
	var nested bool

	tr = site.Rewrites().Types[post.Type]
	base, nested = tr.Base, tr.Nested
	if !tr.Single {
		// Only types whose posts nest, as pages do, have parents of their
		// own type.
		parent = site.Posts[post.Parent]
		base, nested = post.Type, parent != nil && parent.Type == post.Type
	}
	p = "/" + postSlug(post) + "/"
	if nested {
		p = pagePath(site, post)
	}
	if base != "" {
		p = "/" + base + p
	}
	return p
}

// pagePath is a page's path: its ancestors' slugs, then its own.
func pagePath(site *wpsrc.Site, post *wpsrc.Post) string {
	var parts []string
	var seen map[int]bool
	var cur *wpsrc.Post

	seen = map[int]bool{}
	for cur = post; cur != nil && !seen[cur.ID]; cur = site.Posts[cur.Parent] {
		seen[cur.ID] = true
		parts = append([]string{postSlug(cur)}, parts...)
		if cur.Parent == 0 {
			break
		}
	}
	return "/" + strings.Join(parts, "/") + "/"
}

// postSlug is post_name, or a slug made from the title for unpublished posts.
func postSlug(post *wpsrc.Post) (slug string) {
	slug = post.Name
	if slug != "" {
		goto end
	}
	slug = strings.Trim(reTitleChars.ReplaceAllString(strings.ToLower(html.UnescapeString(post.Title)), "-"), "-")
	if slug != "" {
		goto end
	}
	slug = strconv.Itoa(post.ID)
end:
	return slug
}

func firstCategory(post *wpsrc.Post) (slug string) {
	slug = "uncategorized"
	for _, t := range post.Terms {
		if t.Taxonomy == wpsrc.CategoryTaxonomy {
			slug = t.Slug
			break
		}
	}
	return slug
}

// ---------------------------------------------------------------- times

const wpDateLayout = "2006-01-02 15:04:05"

// maxZoneOffset is the farthest any time zone is from GMT.
const maxZoneOffset = 14 * time.Hour

// wpLocalTime returns the post's local WordPress time with its real UTC
// offset, so Hugo shows the same date WordPress did.

func wpLocalTime(gmt, local string) (out string) {
	var g, l string
	var gt, lt time.Time
	var offset time.Duration
	var err error

	g, l = wpTime(gmt, ""), wpTime(local, "")
	if g == "" || l == "" {
		out = wpTime(gmt, local)
		goto end
	}
	gt, err = time.Parse(time.RFC3339, g)
	if err != nil {
		out = g
		goto end
	}
	lt, err = time.Parse(time.RFC3339, l)
	if err != nil {
		out = g
		goto end
	}
	offset = lt.Sub(gt)
	if offset > maxZoneOffset || offset < -maxZoneOffset {
		// No time zone is that far from GMT, so the GMT time is wrong.
		out = l
		goto end
	}
	out = gt.In(time.FixedZone("", int(offset.Seconds()))).Format(time.RFC3339)
end:
	return out
}

// wpTime formats a WordPress GMT time (or the local one when GMT is unset)
// as RFC 3339 UTC, or "" when neither is set.
func wpTime(gmt, local string) (out string) {
	var v string
	var t time.Time
	var err error

	v = gmt
	if v == "" || strings.HasPrefix(v, "0000") {
		v = local
	}
	if v == "" || strings.HasPrefix(v, "0000") {
		goto end
	}
	t, err = time.Parse(wpDateLayout, v)
	if err != nil {
		goto end
	}
	out = t.UTC().Format(time.RFC3339)
end:
	return out
}

// ---------------------------------------------------------------- slugs

// dashSlug splits a title into words at whitespace and dash-like separators
// and keeps only ASCII letters and digits within each word, the way some old
// blog engines built slugs minus the word breaks: "ASP.NET 2.0 Rocks!" →
// "aspnet-20-rocks". A # after a letter becomes a dash ("C# 2.0" → "c--20").
func dashSlug(title string) string {
	var t string
	var words, out []string
	var b strings.Builder

	t = strings.ToLower(html.UnescapeString(title))
	t = strings.NewReplacer("...", " ", "…", " ").Replace(t)
	words = strings.FieldsFunc(t, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("/-–—_:|+&,;", r)
	})
	for _, w := range words {
		b.Reset()
		for _, r := range w {
			switch {
			case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
				b.WriteRune(r)
			case r == '#' && b.Len() > 0:
				b.WriteRune('-')
			}
		}
		if b.Len() > 0 {
			out = append(out, b.String())
		}
	}
	return strings.Trim(strings.Join(out, "-"), "-")
}

// redash returns the dashed path for a path whose last segment is the
// post's title squeezed together, or "" when it does not qualify.
func redash(wpPath, title string) (newPath string) {
	var trimmed, dir, slug, ds string
	var i int

	trimmed = strings.TrimSuffix(wpPath, "/")
	i = strings.LastIndex(trimmed, "/")
	if i < 0 {
		goto end
	}
	dir, slug = trimmed[:i+1], trimmed[i+1:]
	if slug == "" || strings.Contains(slug, "-") {
		goto end
	}
	ds = dashSlug(title)
	if !strings.Contains(ds, "-") || strings.ReplaceAll(ds, "-", "") != strings.ToLower(slug) {
		goto end
	}
	newPath = dir + ds + "/"
end:
	return newPath
}

// rePhoton is a Jetpack Photon CDN URL: https://i0.wp.com/<host>/<path>.
var rePhoton = regexp.MustCompile(`(?i)^(?:https?:)?//i[0-3]\.wp\.com/([^?#]+)(?:\?[^#]*)?(#.*)?$`)

// unwrapPhoton turns a Jetpack Photon URL back into the URL of the file it
// serves, dropping Photon's resize query; other URLs pass through.
func unwrapPhoton(u string) (out string) {
	var m []string

	out = u
	m = rePhoton.FindStringSubmatch(strings.TrimSpace(u))
	if m != nil {
		out = "https://" + m[1] + m[2]
	}
	return out
}

// reMediaFile is a URL path naming a media file, whose query only tells a
// CDN or WordPress how to resize or cache it.
var reMediaFile = regexp.MustCompile(`(?i)\.(?:` + mediaExts + `)$`)

// isMediaPath reports whether a URL path names a media file.
func isMediaPath(p string) bool {
	return reMediaFile.MatchString(p)
}

// fragmentOf returns the #fragment of a "?query#fragment" suffix, or "".
func fragmentOf(suffix string) (frag string) {
	var i int

	i = strings.Index(suffix, "#")
	if i >= 0 {
		frag = suffix[i:]
	}
	return frag
}
