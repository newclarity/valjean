package migrate

import (
	"fmt"
	"sort"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// URLStatus says what an old WordPress URL leads to in the Hugo site.
type URLStatus string

const (
	// URLPage means a Hugo page is at the old URL itself.
	URLPage URLStatus = "page"
	// URLAlias means a page lists the old URL in its aliases.
	URLAlias URLStatus = "alias"
	// URLRedirect means an exact redirect covers the old URL.
	URLRedirect URLStatus = "redirect"
	// URLRule means a regex redirect rule covers the old URL; only a 404 page
	// script that reads redirects.json applies it.
	URLRule URLStatus = "rule"
	// URLDraft means the old URL's page was converted as a draft, so the
	// published site does not have it.
	URLDraft URLStatus = "draft"
	// URLMissing means nothing answers the old URL.
	URLMissing URLStatus = "missing"
)

// URLStatuses lists every status in report order.
var URLStatuses = []URLStatus{URLPage, URLAlias, URLRedirect, URLRule, URLDraft, URLMissing}

// Kinds of old URL.
const (
	HomeURL       = "home"
	FeedURL       = "feed"
	AttachmentURL = "attachment"
	TermURL       = "term"
	AuthorURL     = "author"
	DateURL       = "date"
	// ArchiveURL is a custom post type's list page.
	ArchiveURL = "archive"
)

// internalTypes are WordPress post types that never had public pages,
// though a WXR export may record a URL for them.
var internalTypes = map[string]bool{
	"nav_menu_item": true, "custom_css": true, "customize_changeset": true,
	"oembed_cache": true, "user_request": true, "revision": true,
	"wp_block": true, "wp_template": true, "wp_template_part": true,
	"wp_global_styles": true, "wp_navigation": true, "wp_font_family": true,
	"wp_font_face": true, contactForm7Type: true, jetpackFormType: true,
}

// OldURL is one URL the WordPress site answered, and what it leads to now.
type OldURL struct {
	Site string
	// Kind is a post type, or one of HomeURL, FeedURL, AttachmentURL,
	// TermURL, AuthorURL, DateURL and ArchiveURL.
	Kind   string
	Path   string
	Status URLStatus
	// Target is where an alias, redirect or rule sends the URL.
	Target string
}

// CoverageCounts counts old URLs by status.
func (plan *Plan) CoverageCounts() (counts map[URLStatus]int) {
	counts = map[URLStatus]int{}
	for _, u := range plan.Coverage {
		counts[u.Status]++
	}
	return counts
}

// coverageReport renders url-coverage.tsv.
func (plan *Plan) coverageReport() []byte {
	var b strings.Builder

	b.WriteString("# Every URL the WordPress site answered and what it leads to in the Hugo site.\n")
	b.WriteString("# Day archives, pagination and per-post comment feeds are not listed.\n")
	b.WriteString("site\tkind\told_path\tstatus\ttarget\n")
	for _, u := range plan.Coverage {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\n", u.Site, u.Kind, u.Path, u.Status, u.Target)
	}
	return []byte(b.String())
}

// coverage lists every old URL of every site and resolves each one against
// the finished plan.
func (p *planner) coverage() {
	var aliases map[string]string
	var seen map[string]bool
	var add func(sp *SitePlan, kind, path string)

	aliases = map[string]string{}
	for _, e := range p.entries {
		for _, a := range e.alias {
			aliases[pathKey(a)] = e.path
		}
	}
	add = func(sp *SitePlan, kind, path string) {
		var k string

		k = sp.Spec.Key + " " + pathKey(path)
		if path == "" || strings.Contains(path, "?") || seen[k] {
			return
		}
		seen[k] = true
		p.plan.Coverage = append(p.plan.Coverage, p.resolveOld(OldURL{Site: sp.Spec.Key, Kind: kind, Path: path}, aliases))
	}
	seen = map[string]bool{}
	for _, sp := range p.plan.Sites {
		p.oldURLs(sp, func(kind, path string) { add(sp, kind, path) })
	}
	sort.SliceStable(p.plan.Coverage, func(i, j int) bool {
		a, b := p.plan.Coverage[i], p.plan.Coverage[j]
		if a.Site != b.Site {
			return a.Site < b.Site
		}
		return a.Path < b.Path
	})
}

// oldURLs calls add with each URL one site answered: the home page and its
// feeds, published posts and pages, attachment pages, and the term, author,
// year and month archives and custom post types' list pages that listed at
// least one published post.
func (p *planner) oldURLs(sp *SitePlan, add func(kind, path string)) {
	var site *wpsrc.Site
	var mapper *termMapper
	var base, link, author, archive string

	site = sp.Source.Site
	mapper = &termMapper{spec: sp.Spec, site: site, names: p.plan.Terms, explicit: p.explicit}
	add(HomeURL, "/")
	add(FeedURL, "/feed/")
	add(FeedURL, "/comments/feed/")
	for _, post := range site.SortedPosts() {
		link = p.hosts.localPath(post.Link)
		switch {
		case post.Type == wpsrc.AttachmentType:
			// Only the WXR records an attachment page's URL.
			if !hasHiddenParent(site, post) {
				add(AttachmentURL, link)
			}
			continue
		case post.Status != wpsrc.PublishStatus || internalTypes[post.Type]:
			continue
		case sp.Spec.ConvertsType(post.Type):
			add(post.Type, p.wpPath(site, post))
			archive = archivePath(site, post.Type)
			if archive != "" {
				add(ArchiveURL, archive)
				add(FeedURL, archive+"feed/")
			}
		default:
			// A type the site does not convert counts only when the WXR
			// recorded its URL; it may never have been public.
			add(post.Type, link)
			continue
		}
		for _, ref := range post.Terms {
			if !listsPost(ref.Taxonomy, post) || mapper.hugoTaxonomy(ref.Taxonomy) == "" {
				continue
			}
			base = termBase(site, ref.Taxonomy)
			add(TermURL, "/"+base+"/"+ref.Slug+"/")
			add(FeedURL, "/"+base+"/"+ref.Slug+"/feed/")
		}
		if post.Type != wpsrc.PostType {
			continue
		}
		if len(post.Date) >= 7 {
			add(DateURL, "/"+post.Date[:4]+"/")
			add(DateURL, "/"+post.Date[:4]+"/"+post.Date[5:7]+"/")
		}
		author = site.Authors[post.Author]
		if author != "" {
			add(AuthorURL, "/author/"+author+"/")
		}
	}
}

// listsPost reports whether a taxonomy's archives listed a post: those of
// categories and tags show only blog posts.
func listsPost(taxonomy string, post *wpsrc.Post) bool {
	return isCustomTaxonomy(taxonomy) || post.Type == wpsrc.PostType
}

// resolveOld finds what an old URL leads to.
func (p *planner) resolveOld(u OldURL, aliases map[string]string) OldURL {
	var k, target string
	var e *planned
	var ok bool

	k = pathKey(u.Path)
	e, ok = p.byPath[k]
	if ok {
		u.Status = URLPage
		if e.draft {
			u.Status = URLDraft
		}
		goto end
	}
	target, ok = aliases[k]
	if ok {
		u.Status, u.Target = URLAlias, target
		e = p.byPath[pathKey(target)]
		if e != nil && e.draft {
			u.Status = URLDraft
		}
		goto end
	}
	target, ok = p.plan.Redirects.Exact[k]
	if ok {
		u.Status, u.Target = URLRedirect, target
		goto end
	}
	target, ok = p.applyRules(u.Path)
	if ok {
		u.Status, u.Target = URLRule, target
		goto end
	}
	if p.generated(k) {
		u.Status = URLPage
		goto end
	}
	u.Status = URLMissing
end:
	return u
}

// generated reports whether Hugo builds a page at k without a content file
// valjean wrote for it: the home page, taxonomy and term lists, custom post
// types' lists, and the date archives when they are on.
func (p *planner) generated(k string) (ok bool) {
	var parts []string
	var month string

	if k == "/" {
		ok = true
		goto end
	}
	parts = strings.Split(strings.Trim(k, "/"), "/")
	switch len(parts) {
	case 1:
		_, ok = p.plan.Terms[parts[0]]
		ok = ok || p.sections[parts[0]]
		if ok {
			goto end
		}
	case 2:
		_, ok = p.plan.Terms[parts[0]][parts[1]]
		if ok {
			goto end
		}
	}
	if !p.plan.Settings.DateArchives || len(parts) > 2 || len(parts[0]) != 4 {
		goto end
	}
	for month = range p.plan.Months {
		if len(parts) == 1 && strings.HasPrefix(month, parts[0]+"-") ||
			len(parts) == 2 && month == parts[0]+"-"+parts[1] {
			ok = true
			break
		}
	}
end:
	return ok
}
