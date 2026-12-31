package migrate

import (
	"fmt"
	"sort"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// RedirectURL is the kind of an old URL known only from a redirect.
const RedirectURL = "redirect"

// oldURLsReport renders old-urls.tsv, which `valjean redirects build` reads.
func (plan *Plan) oldURLsReport() []byte {
	var b strings.Builder

	b.WriteString("site\tkind\t" + OldPathColumn + "\n")
	for _, u := range plan.OldURLs {
		fmt.Fprintf(&b, "%s\t%s\t%s\n", u.Site, u.Kind, u.Path)
	}
	return []byte(b.String())
}

// OldPathColumn is the column of old-urls.tsv that holds the paths.
const OldPathColumn = "old_path"

// listOldURLs collects every old URL of every site, in its original case.
func (p *planner) listOldURLs() {
	var seen map[string]bool
	var add func(site, kind, path string)

	seen = map[string]bool{}
	add = func(site, kind, path string) {
		if path == "" || strings.Contains(path, "?") || seen[site+" "+path] {
			return
		}
		seen[site+" "+path] = true
		p.plan.OldURLs = append(p.plan.OldURLs, OldURL{Site: site, Kind: kind, Path: path})
	}
	for _, sp := range p.plan.Sites {
		p.oldURLs(sp, func(kind, path string) { add(sp.Spec.Key, kind, path) })
		p.listViews(sp, func(kind, path string) { add(sp.Spec.Key, kind, path) })
	}
	// Redirects are one table for every site, so they carry no site key.
	for _, pair := range p.plan.Redirects.sortedExact() {
		add("", RedirectURL, pair[0])
	}
	sort.SliceStable(p.plan.OldURLs, func(i, j int) bool {
		a, b := p.plan.OldURLs[i], p.plan.OldURLs[j]
		if a.Site != b.Site {
			return a.Site < b.Site
		}
		return a.Path < b.Path
	})
}

// listViews calls add with the URLs coverage leaves out because they only
// show other pages' content: each post's comment feed, day archives, author
// feeds, and the further pages of every archive.
func (p *planner) listViews(sp *SitePlan, add func(kind, path string)) {
	var site *wpsrc.Site
	var mapper *termMapper
	var counts map[string]int
	var kinds map[string]string
	var count func(kind, path string)
	var author, archive, y, m, d string
	var perPage int

	site = sp.Source.Site
	mapper = &termMapper{spec: sp.Spec, site: site, names: p.plan.Terms, explicit: p.explicit}
	counts, kinds = map[string]int{}, map[string]string{}
	count = func(kind, path string) {
		counts[path]++
		kinds[path] = kind
	}
	for _, post := range site.SortedPosts() {
		if post.Status != wpsrc.PublishStatus || internalTypes[post.Type] || !sp.Spec.ConvertsType(post.Type) {
			continue
		}
		add(FeedURL, withFeed(p.wpPath(site, post)))
		for _, ref := range post.Terms {
			if listsPost(ref.Taxonomy, post) && mapper.hugoTaxonomy(ref.Taxonomy) != "" {
				count(TermURL, "/"+termBase(site, ref.Taxonomy)+"/"+ref.Slug+"/")
			}
		}
		if post.Type != wpsrc.PostType {
			archive = archivePath(site, post.Type)
			if archive != "" {
				count(ArchiveURL, archive)
			}
			continue
		}
		count(HomeURL, "/")
		if len(post.Date) >= 10 {
			y, m, d = post.Date[:4], post.Date[5:7], post.Date[8:10]
			count(DateURL, "/"+y+"/")
			count(DateURL, "/"+y+"/"+m+"/")
			count(DateURL, "/"+y+"/"+m+"/"+d+"/")
			add(DateURL, "/"+y+"/"+m+"/"+d+"/")
		}
		author = site.Authors[post.Author]
		if author != "" {
			count(AuthorURL, "/author/"+author+"/")
			add(FeedURL, "/author/"+author+"/feed/")
		}
	}
	perPage = site.PostsPerPage()
	for path, n := range counts {
		for i := 2; i <= (n+perPage-1)/perPage; i++ {
			add(kinds[path], fmt.Sprintf("%spage/%d/", path, i))
		}
	}
}

// withFeed is the URL of a page's comment feed.
func withFeed(path string) string {
	return strings.TrimSuffix(path, "/") + "/feed/"
}
