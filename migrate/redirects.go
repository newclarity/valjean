package migrate

import (
	"bufio"
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

// Redirects is every redirect the conversion produces. redirects.json holds
// all of it; server formats hold Exact only.
type Redirects struct {
	// Exact maps a lowercase old path to its target.
	Exact map[string]string `json:"exact"`
	// Rules are regular-expression redirects, tried in order.
	Rules [][2]string `json:"rules"`
	// IDs maps site key → WordPress post ID → path, for ?p=ID and
	// ?page_id=ID shortlinks.
	IDs map[string]map[string]string `json:"ids"`
	// original keeps each old path as first written, for case-sensitive servers.
	original map[string]string
}

func newRedirects() *Redirects {
	return &Redirects{
		Exact:    map[string]string{},
		IDs:      map[string]map[string]string{},
		original: map[string]string{},
	}
}

// add records an exact redirect unless it would point at itself or one is
// already recorded for the path.
func (r *Redirects) add(from, to string) {
	var k string
	var found bool

	k = pathKey(from)
	if k == "" || k == pathKey(to) {
		return
	}
	_, found = r.Exact[k]
	if found {
		return
	}
	r.Exact[k] = to
	r.original[k] = from
}

// resolveChains points every redirect at its final target, so an old URL
// takes one hop, not several.
func (r *Redirects) resolveChains() {
	var target, next string
	var ok bool

	for from := range r.Exact {
		target = r.Exact[from]
		for i := 0; i < 10; i++ {
			next, ok = r.Exact[pathKey(target)]
			if !ok || pathKey(next) == from {
				break
			}
			target = next
		}
		r.Exact[from] = target
	}
	for _, ids := range r.IDs {
		for id, to := range ids {
			next, ok = r.Exact[pathKey(to)]
			if ok {
				ids[id] = next
			}
		}
	}
}

// sortedExact returns the exact redirects ordered by old path, with each
// old path as it was first written.
func (r *Redirects) sortedExact() (pairs [][2]string) {
	var orig string

	for from, to := range r.Exact {
		orig = r.original[from]
		if orig == "" {
			orig = from
		}
		pairs = append(pairs, [2]string{orig, to})
	}
	sort.Slice(pairs, func(i, j int) bool {
		return pairs[i][0] < pairs[j][0]
	})
	return pairs
}

// addUserRedirects adds the site file's exact redirects, files and rules.
func (p *planner) addUserRedirects(sp *SitePlan) (err error) {
	var rd *sitespec.Redirects
	var pairs [][2]string
	var re *regexp.Regexp

	rd = &sp.Spec.Redirects
	for from, to := range rd.Exact {
		p.userRedirect(from, to)
	}
	for _, f := range rd.Files {
		pairs, err = readRedirectFile(sp.Spec, f)
		if err != nil {
			goto end
		}
		for _, pair := range pairs {
			p.userRedirect(pair[0], pair[1])
		}
	}
	for _, rule := range rd.Rules {
		p.plan.Redirects.Rules = append(p.plan.Redirects.Rules, [2]string{rule.From, rule.To})
		re, err = regexp.Compile(`(?i)^(?:` + rule.From + `)`)
		if err != nil {
			err = NewErr(ErrInvalidRule, "from", rule.From, err)
			goto end
		}
		p.rules = append(p.rules, linkRule{re: re, to: rule.To})
	}
end:
	return err
}

// userRedirect adds a redirect from a site file, mapping both ends through
// the planned paths.
func (p *planner) userRedirect(from, to string) {
	var mapped, old string
	var ok bool

	old = p.hosts.localPath(from)
	if old == "" {
		old = from
	}
	old, _ = splitSuffix(old)
	to = p.rewriter(nil)(to)
	mapped, ok = p.linkMap[pathKey(to)]
	if ok {
		to = mapped
	}
	p.plan.Redirects.add(old, to)
	_, ok = p.linkMap[pathKey(old)]
	if !ok {
		p.linkMap[pathKey(old)] = to
	}
}

// readRedirectFile reads old → new pairs from a TSV whose header row names
// its columns.
func readRedirectFile(spec *sitespec.Spec, f sitespec.RedirectFile) (pairs [][2]string, err error) {
	var data []byte
	var sc *bufio.Scanner
	var header, fields []string
	var oldCol, newCol int
	var oldName, newName string
	var fp dt.Filepath

	oldName, newName = f.Old, f.New
	if oldName == "" {
		oldName = "old"
	}
	if newName == "" {
		newName = "new"
	}
	fp, err = spec.Path(f.Path)
	if err != nil {
		goto end
	}
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingRedirectFile, fp.ErrKV(), err)
		goto end
	}
	sc = bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	oldCol, newCol = -1, -1
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "#") || strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		fields = strings.Split(sc.Text(), "\t")
		if header == nil {
			header = fields
			oldCol, newCol = indexOf(header, oldName), indexOf(header, newName)
			if oldCol < 0 || newCol < 0 {
				err = NewErr(ErrRedirectFileColumns, fp.ErrKV(), "old", oldName, "new", newName, "header", strings.Join(header, ","))
				goto end
			}
			continue
		}
		if oldCol >= len(fields) || newCol >= len(fields) || fields[oldCol] == "" || fields[newCol] == "" {
			continue
		}
		pairs = append(pairs, [2]string{fields[oldCol], fields[newCol]})
	}
	err = sc.Err()
end:
	return pairs, err
}

func indexOf(list []string, s string) (i int) {
	i = -1
	for j, v := range list {
		if strings.TrimSpace(v) == s {
			i = j
			break
		}
	}
	return i
}

// redirectTerms redirects WordPress's term archive URLs to the Hugo terms
// they became, or to the taxonomy's list page when a term was dropped.
func (p *planner) redirectTerms(sp *SitePlan) {
	var site *wpsrc.Site
	var mapper *termMapper
	var base, hugoTax, from, to, feed string
	var targets []termTarget
	var empty bool

	site = sp.Source.Site
	mapper = &termMapper{spec: sp.Spec, site: site, names: p.plan.Terms, explicit: p.explicit}
	for wpTax, names := range site.TermNames {
		hugoTax = mapper.hugoTaxonomy(wpTax)
		if hugoTax == "" {
			continue
		}
		base = termBase(site, wpTax)
		// The taxonomy's own index, such as /category/ → /categories/.
		p.plan.Redirects.add("/"+base+"/", "/"+hugoTax+"/")
		for slug := range names {
			from = "/" + base + "/" + slug + "/"
			targets = mapper.targets(wpTax, slug)
			to = "/" + hugoTax + "/"
			feed = siteFeed
			// A term no page has gets no page from Hugo either.
			empty = len(targets) == 0 || !p.hasTerm(targets[0])
			if !empty {
				to = "/" + targets[0].tax + "/" + targets[0].slug + "/"
				feed = to + "index.xml"
			}
			p.plan.Redirects.add(from, to)
			p.plan.Redirects.add(from+"feed/", feed)
			// Unless the site file sends it somewhere better.
			if empty && p.plan.Redirects.Exact[pathKey(from)] == to {
				p.emptyTerms[pathKey(from)] = true
			}
		}
	}
}

// hasTerm reports whether any converted page is filed under a Hugo term.
func (p *planner) hasTerm(t termTarget) (ok bool) {
	_, ok = p.plan.Terms[t.tax][t.slug]
	return ok
}

// siteFeed is the RSS feed Hugo writes for the whole site.
const siteFeed = "/index.xml"

// wpSiteFeeds are the site-wide feed URLs WordPress serves. Hugo has no
// comments feed, so its URL goes to the posts feed rather than nowhere.
var wpSiteFeeds = []string{
	"/feed/", "/feed/rss/", "/feed/rss2/", "/feed/atom/", "/feed/rdf/", "/comments/feed/",
}

// redirectFeeds sends the site-wide feed URLs to Hugo's feed.
func (p *planner) redirectFeeds() {
	for _, from := range wpSiteFeeds {
		p.plan.Redirects.add(from, siteFeed)
	}
}

// termBase is the first URL segment of a WordPress taxonomy's archives.
func termBase(site *wpsrc.Site, wpTax string) (base string) {
	switch wpTax {
	case wpsrc.CategoryTaxonomy:
		base = site.CategoryBase()
	case wpsrc.TagTaxonomy:
		base = site.TagBase()
	default:
		base = site.Rewrites().Taxonomies[wpTax]
		if base == "" {
			base = wpTax
		}
	}
	return base
}

// ---------------------------------------------------------------- formats

// netlifyRedirects renders a _redirects file. Netlify gets the shortlink
// rules; Cloudflare Pages can't match query strings, so it gets none.
func netlifyRedirects(r *Redirects, links []Shortlink) []byte {
	var b strings.Builder

	b.WriteString("# Generated by valjean. Regex rules are in redirects.json.\n")
	b.WriteString(netlifyShortlinks(links))
	for _, pair := range r.sortedExact() {
		fmt.Fprintf(&b, "%s %s 301\n", spaceSafe(pair[0]), spaceSafe(pair[1]))
	}
	return []byte(b.String())
}

// apacheRedirects renders .htaccess RewriteRule lines (mod_rewrite). The
// simpler mod_alias directives won't do: Redirect matches by prefix, so one
// for /category/ would also catch /category/news/feed/, and RedirectMatch
// encodes its target a second time.
func apacheRedirects(r *Redirects, links []Shortlink) []byte {
	var b strings.Builder

	b.WriteString("# Generated by valjean. Regex rules are in redirects.json.\n")
	b.WriteString("RewriteEngine On\n")
	b.WriteString(apacheShortlinks(links))
	for _, pair := range r.sortedExact() {
		fmt.Fprintf(&b, "RewriteRule %s %s [R=301,NE,L]\n", rewritePattern(pair[0]), rewriteTarget(pair[1]))
	}
	return []byte(b.String())
}

// nginxRedirects renders location blocks for an nginx server block to include.
func nginxRedirects(r *Redirects, links []Shortlink) []byte {
	var b strings.Builder

	b.WriteString("# Generated by valjean; include it inside a server block.\n")
	b.WriteString("# Regex rules are in redirects.json.\n")
	b.WriteString(nginxShortlinkIfs(links))
	for _, pair := range r.sortedExact() {
		fmt.Fprintf(&b, "location = %s { return 301 %s; }\n", quoteConf(unescapePath(pair[0])), quoteConf(encodeTarget(pair[1])))
	}
	return []byte(b.String())
}

// spaceSafe percent-encodes characters a whitespace-separated format can't hold.
func spaceSafe(p string) string {
	return strings.NewReplacer(" ", "%20", "\t", "%09").Replace(p)
}

// quoteConf double-quotes a string for Apache and nginx config files.
func quoteConf(p string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p) + `"`
}

// rewritePattern is a quoted RewriteRule pattern matching exactly one path.
// In .htaccess the path has no leading slash. mod_rewrite reads backslashes
// as they are, so this differs from quoteConf, and it ends the argument at a
// quote even when escaped, so a quote becomes \x22.
func rewritePattern(from string) string {
	from = strings.TrimPrefix(unescapePath(from), "/")
	return `"^` + strings.ReplaceAll(regexp.QuoteMeta(from), `"`, `\x22`) + `$"`
}

// rewriteTarget is a quoted RewriteRule target. It is already encoded, so its
// rule needs the NE flag, and \% keeps %2 from being a back-reference.
func rewriteTarget(to string) string {
	return `"` + strings.ReplaceAll(encodeTarget(to), "%", `\%`) + `"`
}

// targetChars are the characters besides letters and digits that a URL may
// hold as they are. $ is left out, though URLs allow it, because Apache and
// nginx both expand it.
const targetChars = "-._~:/?#[]@!&'()*+,;="

// encodeTarget percent-encodes what a Location header can't hold, such as
// spaces and accented letters. What is already encoded stays as it is.
func encodeTarget(to string) string {
	var b strings.Builder

	for i := range len(to) {
		c := to[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			strings.IndexByte(targetChars, c) >= 0,
			c == '%' && reEncodedByte.MatchString(to[i:]):
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// reEncodedByte matches a percent-encoded byte at the start of a string.
var reEncodedByte = regexp.MustCompile(`^%[0-9A-Fa-f]{2}`)

// unescapePath decodes %XX in a path, which Apache and nginx match decoded.
func unescapePath(p string) (out string) {
	var err error

	out, err = url.PathUnescape(p)
	if err != nil {
		out = p
	}
	return out
}
