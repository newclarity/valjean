package migrate

import (
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// Post types WordPress keeps a block theme's customizations in.
const (
	templateType     = "wp_template"
	templatePartType = "wp_template_part"
	navigationType   = "wp_navigation"
)

const (
	themeTaxonomy = "wp_theme"
	areaTaxonomy  = "wp_template_part_area"
	headerArea    = "header"
	footerArea    = "footer"
	// frontPageTemplate is the template WordPress uses for the home page
	// before any other.
	frontPageTemplate = "front-page"
)

// maxPartDepth stops template parts that include each other.
const maxPartDepth = 10

// excerptLen is how much of a template part's text a warning quotes.
const excerptLen = 80

// blockTheme is what the sources hold of a site's active block theme: the
// templates and parts edited in the Site Editor. The rest is in the theme's
// own files, which valjean does not read.
type blockTheme struct {
	templates map[string]*wpsrc.Post
	parts     map[string]*wpsrc.Post
	// partSlugs are the parts' slugs in post ID order.
	partSlugs []string
}

// loadBlockTheme gathers the active theme's templates and parts. A WXR
// export doesn't name the active theme, so then every theme's count, the
// newest first.
func loadBlockTheme(site *wpsrc.Site) (t *blockTheme) {
	var active string

	t = &blockTheme{templates: map[string]*wpsrc.Post{}, parts: map[string]*wpsrc.Post{}}
	active = site.Options[wpsrc.StylesheetOption]
	for _, post := range site.SortedPosts() {
		if post.Status != wpsrc.PublishStatus || active != "" && !strings.EqualFold(termOf(post, themeTaxonomy), active) {
			continue
		}
		switch post.Type {
		case templateType:
			t.templates[post.Name] = post
		case templatePartType:
			if t.parts[post.Name] == nil {
				t.partSlugs = append(t.partSlugs, post.Name)
			}
			t.parts[post.Name] = post
		}
	}
	return t
}

// used reports whether the sources show the theme is a block theme.
func (t *blockTheme) used() bool {
	return len(t.templates)+len(t.parts) > 0
}

// termOf is the name of a post's term in a taxonomy, or "". WordPress finds
// a template's theme by the term's name, not its slug.
func termOf(post *wpsrc.Post, taxonomy string) (name string) {
	for _, ref := range post.Terms {
		if ref.Taxonomy == taxonomy {
			name = ref.Name
			break
		}
	}
	return name
}

// isSharedPart reports whether a part is the header or footer of the whole
// site, which the Hugo theme provides. A header made for one template, such
// as header-home, is that page's own content.
func isSharedPart(slug string) bool {
	return slug == headerArea || slug == footerArea
}

// planHome decides what the site's home page and posts page are, from its
// reading settings and its theme's front-page template. Only the first site
// of a merge has them; there is one home page.
func (p *planner) planHome(sp *SitePlan) {
	var site *wpsrc.Site
	var tpl, front *wpsrc.Post
	var content string

	site = sp.Source.Site
	p.theme = loadBlockTheme(site)
	p.homeSite = sp
	p.postsPageID = site.PostsPageID()
	front = p.frontPage(site)
	if front != nil {
		p.homeID = front.ID
		content = front.Content
	}
	tpl = p.theme.templates[frontPageTemplate]
	if tpl == nil {
		goto end
	}
	p.used[tpl] = true
	content = p.expandTemplate(tpl.Content, content, 0)
	if front == nil {
		// The latest posts were on the home page, inside this template.
		if !hasContent(content) {
			goto end
		}
		front = &wpsrc.Post{
			ID: tpl.ID, Type: wpsrc.PageType, Status: wpsrc.PublishStatus,
			Title: site.Options[wpsrc.BlogNameOption],
			Date:  tpl.Date, DateGMT: tpl.DateGMT, Modified: tpl.Modified,
		}
		p.madeHome = front
	}
	p.homeContent = &content
end:
	return
}

// frontPage is the page WordPress showed at the site's root, or nil. A WXR
// export names it only by its link.
func (p *planner) frontPage(site *wpsrc.Site) (front *wpsrc.Post) {
	var post *wpsrc.Post

	post = site.Posts[site.FrontPageID()]
	if post != nil && post.Type == wpsrc.PageType && post.Status == wpsrc.PublishStatus {
		front = post
		goto end
	}
	for _, post = range site.SortedPosts() {
		if post.Type == wpsrc.PageType && post.Status == wpsrc.PublishStatus && p.isSiteRoot(post.Link) {
			front = post
			break
		}
	}
end:
	return front
}

// expandTemplate returns a template's blocks with its parts and the page's
// own content put in place. The shared header and footer are left out.
func (p *planner) expandTemplate(src, content string, depth int) string {
	return replaceBlocks(src, func(b *block) (text string, ok bool) {
		var part *wpsrc.Post
		var slug string

		switch b.name {
		case "post-content":
			ok = true
			text = content
			if !strings.Contains(text, "<!-- wp:") {
				text = autop(text)
			}
		case "query":
			// Its posts come from the Hugo site; what it holds besides is
			// their layout. Keep a mark so that it is reported.
			text, ok = "<!-- wp:query /-->", true
		case "template-part":
			slug = b.text("slug")
			if isSharedPart(slug) {
				ok = true
				goto end
			}
			part = p.theme.parts[slug]
			if part == nil || depth >= maxPartDepth {
				goto end
			}
			p.used[part] = true
			text, ok = p.expandTemplate(part.Content, content, depth+1), true
		}
	end:
		return text, ok
	})
}

// hasContent reports whether block markup shows any text or image itself.
func hasContent(src string) bool {
	return strings.Contains(src, "<img") || plainText(src) != ""
}

// plainText is the text of block markup, on one line.
func plainText(src string) string {
	src = reWPBlock.ReplaceAllString(src, "")
	return strings.Join(strings.Fields(decodeEntities(reTags.ReplaceAllString(src, " "))), " ")
}

// reportSharedParts warns of a shared header or footer that says something
// besides the site's name and menus, since the Hugo theme's won't.
func (p *planner) reportSharedParts() {
	var text string
	var r []rune

	for _, slug := range p.theme.partSlugs {
		if !isSharedPart(slug) {
			continue
		}
		text = plainText(p.theme.parts[slug].Content)
		if text == "" {
			continue
		}
		r = []rune(text)
		if len(r) > excerptLen {
			text = string(r[:excerptLen]) + "…"
		}
		p.problem(p.homeSite.Spec.Key, "", "the text in the WordPress theme's %s isn't converted; put what you need in your Hugo theme's: %q", slug, text)
	}
}

// isHome and isPostsPage pick out the two pages Hugo keeps in _index.md.
func (p *planner) isHome(sp *SitePlan, post *wpsrc.Post) bool {
	return sp == p.homeSite && p.homeID != 0 && post.ID == p.homeID
}

func (p *planner) isPostsPage(sp *SitePlan, post *wpsrc.Post) bool {
	return sp == p.homeSite && p.postsPageID != 0 && post.ID == p.postsPageID &&
		strings.Trim(p.plan.Settings.PostsDir, "/") != strings.Trim(p.plan.Settings.ContentDir, "/")
}
