// Package oldurls works out where each old URL of a site should go now, as a
// list of exact redirects a server can answer with real HTTP 301s. It
// resolves every old URL against the built Hugo site, so the list never
// points at a page that is not there.
package oldurls

import (
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/mikeschinkel/go-dt"
)

const indexFile = "index.html"

// Build is a built Hugo site: which URL paths it serves, and which of those
// only hold a redirect.
type Build struct {
	// files holds every file's path relative to the build, with slashes.
	// Looking names up here keeps the match case-exact, as on a web server;
	// macOS and Windows file systems ignore case.
	files map[string]bool
	// stubs maps a page's file to where it redirects.
	stubs map[string]string
	// pages holds the URL path of every real page, sorted.
	pages []string
	// byLower maps a page's lowercase path to its real one.
	byLower map[string]string
	// bySlug maps a dated post's squashed slug to its pages, and byYearSlug
	// does so within one year.
	bySlug     map[string][]string
	byYearSlug map[string][]string
	// posts holds the pages with a dated post URL.
	posts []post
}

// post is a page at a dated URL such as /2020/hello/ or /2020/01/hello/.
type post struct {
	path string
	year string
	slug string
}

// OpenBuild reads the site Hugo built into dir.
func OpenBuild(dir dt.DirPath) (b *Build, err error) {
	var rel, target string
	var data []byte
	var stub bool

	b = &Build{
		files:      map[string]bool{},
		stubs:      map[string]string{},
		byLower:    map[string]string{},
		bySlug:     map[string][]string{},
		byYearSlug: map[string][]string{},
	}
	for de, walkErr := range dir.WalkFiles() {
		if walkErr != nil {
			err = NewErr(ErrReadingBuild, dir.ErrKV(), walkErr)
			goto end
		}
		rel = string(dt.DirPath(de.Rel).ToSlash())
		b.files[rel] = true
		if !strings.HasSuffix(rel, ".html") {
			continue
		}
		data, err = dt.FilepathJoin(dir, de.Rel).ReadFile()
		if err != nil {
			err = NewErr(ErrReadingBuild, "file", rel, err)
			goto end
		}
		target, stub = stubTarget(string(data))
		if stub {
			b.stubs[rel] = target
			continue
		}
		b.addPage(pagePath(rel))
	}
	if !b.files[indexFile] {
		err = NewErr(ErrEmptyBuild, dir.ErrKV())
		goto end
	}
	sort.Strings(b.pages)
end:
	return b, err
}

func (b *Build) addPage(path string) {
	var p post
	var dated bool

	b.pages = append(b.pages, path)
	b.byLower[strings.ToLower(path)] = path
	p, dated = parsePost(path)
	if !dated {
		return
	}
	b.posts = append(b.posts, p)
	b.bySlug[squash(p.slug)] = append(b.bySlug[squash(p.slug)], path)
	b.byYearSlug[p.year+"/"+squash(p.slug)] = append(b.byYearSlug[p.year+"/"+squash(p.slug)], path)
}

// find returns the file a static host serves for a URL path: the file
// itself, a folder's index.html, or the file with .html added.
func (b *Build) find(path string) (rel string, ok bool) {
	var base string

	base = strings.Trim(unescape(path), "/")
	for _, rel = range []string{base, strings.TrimPrefix(base+"/"+indexFile, "/"), base + ".html"} {
		ok = b.files[rel]
		if ok {
			goto end
		}
	}
	rel = ""
end:
	return rel, ok
}

// serves reports whether a URL path is a real page or file, not a redirect.
func (b *Build) serves(path string) (ok bool) {
	var rel string

	rel, ok = b.find(path)
	if ok {
		_, ok = b.stubs[rel]
		ok = !ok
	}
	return ok
}

// page returns the real page at a path, ignoring case and a missing trailing
// slash, or "".
func (b *Build) page(path string) (found string) {
	path = strings.ToLower(path)
	found = b.byLower[path]
	if found == "" {
		found = b.byLower[withSlash(path)]
	}
	return found
}

// postLike returns the post whose dated URL differs from path only in the
// slug's dashes, dots and underscores, or "" unless exactly one does.
func (b *Build) postLike(path string) (found string) {
	var p post
	var ok bool

	p, ok = parsePost(withSlash(strings.ToLower(path)))
	if ok {
		found = only(b.byYearSlug[p.year+"/"+squash(p.slug)])
	}
	return found
}

// postBySlug returns the one post with a slug, whatever its date, or "".
func (b *Build) postBySlug(slug string) string {
	return only(b.bySlug[squash(slug)])
}

// postByPrefix returns the one post whose slug starts with prefix, or "".
func (b *Build) postByPrefix(prefix string) string {
	var found []string

	for _, p := range b.posts {
		if strings.HasPrefix(strings.ToLower(p.slug), prefix) {
			found = append(found, p.path)
		}
	}
	return only(found)
}

// stubPaths lists the URL path of every page that only holds a redirect.
func (b *Build) stubPaths() (paths []string) {
	for rel := range b.stubs {
		paths = append(paths, pagePath(rel))
	}
	sort.Strings(paths)
	return paths
}

// pagePath is the URL path of an HTML file in the build.
func pagePath(rel string) string {
	if rel == indexFile || strings.HasSuffix(rel, "/"+indexFile) {
		rel = strings.TrimSuffix(rel, indexFile)
	}
	return (&url.URL{Path: "/" + rel}).EscapedPath()
}

var (
	reHeadEnd = regexp.MustCompile(`(?i)</head>|<body`)
	reRefresh = regexp.MustCompile(`(?i)<meta\s[^>]*http-equiv=["']?refresh\b[^>]*>`)
	reURL     = regexp.MustCompile(`(?i)url=['"]?([^"'>\s]+)`)
)

// stubTarget returns where a page redirects when its head has a meta
// refresh, as the pages Hugo writes for aliases do.
func stubTarget(text string) (target string, ok bool) {
	var loc []int
	var m []string
	var u *url.URL
	var err error

	loc = reHeadEnd.FindStringIndex(text)
	if loc != nil {
		text = text[:loc[0]]
	}
	m = reURL.FindStringSubmatch(reRefresh.FindString(text))
	if m == nil {
		goto end
	}
	target = html.UnescapeString(m[1])
	ok = true
	// Hugo writes the site's own absolute URL.
	u, err = url.Parse(target)
	if err != nil || u.Host == "" {
		goto end
	}
	target = u.EscapedPath()
	if target == "" {
		target = "/"
	}
	if u.Fragment != "" {
		target += "#" + u.EscapedFragment()
	}
end:
	return target, ok
}

var (
	rePost  = regexp.MustCompile(`^/(\d{4})/(?:\d{2}/){0,2}([^/]+)/$`)
	reDigit = regexp.MustCompile(`^\d{1,2}$`)
)

// parsePost splits a dated post URL; a date archive such as /2020/01/ is not
// a post.
func parsePost(path string) (p post, ok bool) {
	var m []string

	m = rePost.FindStringSubmatch(path)
	if m == nil || reDigit.MatchString(m[2]) {
		goto end
	}
	p = post{path: path, year: m[1], slug: m[2]}
	ok = true
end:
	return p, ok
}

// squash drops what old blog engines and hand-typed links get wrong in slugs.
func squash(slug string) string {
	return strings.NewReplacer("-", "", "_", "", ".", "").Replace(strings.ToLower(slug))
}

func withSlash(path string) string {
	if !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path
}

func only(paths []string) (path string) {
	if len(paths) == 1 {
		path = paths[0]
	}
	return path
}

func unescape(path string) (out string) {
	var err error

	out, err = url.PathUnescape(path)
	if err != nil {
		out = path
	}
	return out
}
