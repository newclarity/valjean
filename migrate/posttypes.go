package migrate

import (
	"sort"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// isCustomType reports whether a post type is one that a plugin or theme
// added.
func isCustomType(postType string) bool {
	return postType != wpsrc.PostType && postType != wpsrc.PageType &&
		postType != wpsrc.AttachmentType && !internalTypes[postType]
}

// archivePath is the path of a custom post type's list page, or "" when it
// had none or only a guess could tell.
func archivePath(site *wpsrc.Site, postType string) (path string) {
	if !isCustomType(postType) {
		goto end
	}
	path = site.Rewrites().Types[postType].Archive
	if path != "" {
		path = "/" + path + "/"
	}
end:
	return path
}

// redirectArchives sends each custom post type's list page to the one Hugo
// makes for the type's folder. A page the site had at the same address, such
// as WooCommerce's Shop, stays there instead.
func (p *planner) redirectArchives(sp *SitePlan) {
	var from, to string
	var taken, mapped bool

	for _, postType := range sp.Spec.PostTypes {
		from = archivePath(sp.Source.Site, postType)
		if from == "" || !p.sections[postType] {
			continue
		}
		to = "/" + postType + "/"
		p.plan.Redirects.add(from+"feed/", to+"index.xml")
		_, taken = p.byPath[pathKey(from)]
		if taken {
			continue
		}
		p.plan.Redirects.add(from, to)
		_, mapped = p.linkMap[pathKey(from)]
		if !mapped {
			p.linkMap[pathKey(from)] = to
		}
	}
}

// reportGuesses warns of each custom post type, and each custom taxonomy, whose
// addresses the sources don't tell. A site with plain permalinks had none to
// keep.
func (p *planner) reportGuesses(sp *SitePlan) {
	var site *wpsrc.Site
	var mapper *termMapper
	var types, taxonomies map[string]bool
	var structure string

	site = sp.Source.Site
	structure = site.Options[wpsrc.PermalinkOption]
	if structure == "" {
		return
	}
	mapper = &termMapper{spec: sp.Spec, site: site, names: p.plan.Terms, explicit: p.explicit}
	types, taxonomies = map[string]bool{}, map[string]bool{}
	for _, e := range p.entries {
		if e.site != sp {
			continue
		}
		if isCustomType(e.post.Type) && !site.Rewrites().Types[e.post.Type].Single && !p.hasLink(e.post) {
			types[e.post.Type] = true
		}
		for _, ref := range e.post.Terms {
			// With rules, a taxonomy they leave out had no addresses.
			if !site.Rewrites().Found && isCustomTaxonomy(ref.Taxonomy) && mapper.hugoTaxonomy(ref.Taxonomy) != "" {
				taxonomies[ref.Taxonomy] = true
			}
		}
	}
	for _, name := range sortedNames(taxonomies) {
		p.problem(sp.Spec.Key, "", "the dump doesn't say at which addresses WordPress showed the taxonomy %s, so /%s/<slug>/ is a guess. "+
			"If it's wrong, press Save Changes at Settings, Permalinks in WordPress, open the site once and make a new dump", name, name)
	}
	for _, name := range sortedNames(types) {
		p.problem(sp.Spec.Key, "", "the dump doesn't say at which addresses WordPress showed the post type %s, so /%s/<slug>/ is a guess. "+
			"If it's wrong, add a WordPress export (wxr:) to the site file's sources, which has the address of each post", name, name)
	}
}

func isCustomTaxonomy(name string) bool {
	return name != wpsrc.CategoryTaxonomy && name != wpsrc.TagTaxonomy && !internalTaxonomies[name]
}

func sortedNames(set map[string]bool) (names []string) {
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// hasLink reports whether the WordPress export recorded a post's address.
func (p *planner) hasLink(post *wpsrc.Post) bool {
	path := p.hosts.localPath(post.Link)
	return path != "" && !strings.Contains(path, "?")
}

// hadAddress reports whether a post of a custom type may have had a page
// visitors could see. The export gives a post without one a link like
// /?post_type=x&p=1, and the rewrite rules leave its type out.
func hadAddress(site *wpsrc.Site, post *wpsrc.Post) (ok bool) {
	var rules *wpsrc.Rewrites

	if !isCustomType(post.Type) {
		goto end
	}
	if post.Link != "" {
		ok = !strings.Contains(post.Link, "?")
		goto end
	}
	rules = site.Rewrites()
	_, ok = rules.Types[post.Type]
	ok = ok || !rules.Found
end:
	return ok
}
