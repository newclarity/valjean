package migrate

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/mikeschinkel/go-dt"
	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

// PlanArgs is what BuildPlan needs.
type PlanArgs struct {
	// SiteDir is the Hugo site's root.
	SiteDir  dt.DirPath
	Specs    []*sitespec.Spec
	Settings Settings
	// Shortcodes runs extensions' converters; nil means there are none.
	Shortcodes ShortcodePipeline
	// Context is passed to extensions; nil means context.Background().
	Context context.Context

	// httpClient, when set, reads the old site's pages (for tests).
	httpClient *http.Client
}

// Plan is everything a conversion would write.
type Plan struct {
	SiteDir   dt.DirPath
	Settings  Settings
	Sites     []*SitePlan
	Pages     []*Page
	Terms     map[string]map[string]string // Hugo taxonomy → slug → name
	Redirects *Redirects
	Media     []*MediaRef
	Renames   []Rename
	Months    map[string]bool // "2006-01" of every converted post
	// Permalinks is the plan for Hugo's permalinks setting.
	Permalinks *HugoPermalinks
	// Menus is the plan for Hugo's menus setting.
	Menus *HugoMenus
	// Coverage is every old URL and what it leads to, by site and path.
	Coverage []OldURL
	// OldURLs is every old URL there was, by site and path: what Coverage
	// lists plus day archives, pagination, comment feeds and the old side of
	// each redirect.
	OldURLs []OldURL
	// Shortlinks are the first site's /?p=ID links, for server formats.
	Shortlinks []Shortlink
	// Shortcodes are the unconverted shortcodes, by page.
	Shortcodes []Shortcode
	// Extended counts the shortcodes each extension converted or changed.
	Extended map[string]int
	// DroppedBlocks are the blocks that left nothing to convert, by page.
	DroppedBlocks []DroppedBlock
	// ListShortcodes names the Hugo shortcodes the pages use in place of
	// WordPress's lists.
	ListShortcodes map[string]bool
	// Forms are the WordPress forms the pages show, in the order found, and
	// HugoForms is the plan for the Hugo config's part about them.
	Forms     []*Form
	HugoForms *HugoForms
	// Sidebars are the classic theme's sidebars and footers with widgets.
	Sidebars []*Sidebar
	// UnknownExtensions are the ones the config names that aren't installed.
	UnknownExtensions []string
	// MetaKeys are the postmeta keys on converted posts, most used first.
	MetaKeys []*metaKey
	// URLConflicts are the posts that had the same URL as another post of
	// their site, and what the plan did about each.
	URLConflicts []URLConflict
	Problems     []Problem

	// httpClient, when set, replaces the media download client (for tests).
	httpClient *http.Client
}

// SitePlan is one site's part of the plan.
type SitePlan struct {
	Spec       *sitespec.Spec
	Source     *wpsrc.LoadResult
	Converted  int
	Drafts     int
	Skipped    int
	Redirected int
	Comments   int
	// Ignored counts published items of post types the site does not convert.
	Ignored int
	// IgnoredTypes counts them by post type.
	IgnoredTypes map[string]int
}

// Page is one page bundle to write.
type Page struct {
	Site   string
	ID     int
	Type   string
	WPPath string
	Path   string
	Bundle string // directory relative to the site root
	// Branch is set for a page with pages inside its bundle (nested_pages):
	// it is written as _index.md, a Hugo section.
	Branch bool
	// List is set for the home page and the page that listed the posts, which
	// Hugo keeps in the content and posts folders' own _index.md.
	List bool
	// Featured is the URL path of the featured image, if any.
	Featured    string
	frontMatter *frontMatter
	Body        string
	Comments    []Comment
}

// Rename is a path that slug repair changed.
type Rename struct {
	Site string
	Old  string
	New  string
}

// Problem is something the user should look at. Fatal problems stop convert.
type Problem struct {
	Site    string
	Path    string
	Message string
	Fatal   bool
}

func (p Problem) String() (s string) {
	s = p.Message
	if p.Path != "" {
		s = p.Path + ": " + s
	}
	if p.Site != "" {
		s = p.Site + " " + s
	}
	return s
}

// HasFatal reports whether any problem stops a conversion.
func (p *Plan) HasFatal() (fatal bool) {
	for _, pr := range p.Problems {
		if pr.Fatal {
			fatal = true
			break
		}
	}
	return fatal
}

var (
	reDollarN = regexp.MustCompile(`\$\d`)
	reSlashes = regexp.MustCompile(`/{2,}`)
)

// planned is a post that will become a page, between the two passes.
type planned struct {
	site   *SitePlan
	post   *wpsrc.Post
	item   *sitespec.Item
	wpPath string
	path   string
	draft  bool
	// home and postsPage mark the pages written as _index.md.
	home      bool
	postsPage bool
	alias     []string
	// lost is set when another post kept wpPath, which then never led here.
	lost bool
}

// planner builds a Plan.
type planner struct {
	plan     *Plan
	hosts    *hosts
	homes    []siteHome
	linkMap  map[string]string   // pathKey(old path) → new path
	byPath   map[string]*planned // pathKey(new path) → entry
	entries  []*planned
	media    map[string]*MediaRef
	metaKeys map[string]*metaKey
	mojibake map[string][]mojibakePost
	authors  map[*SitePlan]int
	explicit map[string]map[string]string
	// emptyTerms are the old paths, as path keys, of terms no page uses.
	emptyTerms map[string]bool
	mediaRE    *mediaMatcher
	// menuNames maps a WordPress menu's slug to its Hugo menu's name.
	menuNames map[string]string
	rules     []linkRule
	pipeline  ShortcodePipeline
	ctx       context.Context

	// theme, homeSite and the rest come from planHome.
	theme    *blockTheme
	homeSite *SitePlan
	// homeID and postsPageID are the front page and posts page, or 0.
	homeID      int
	postsPageID int
	// homeContent, when set, replaces the front page's own content.
	homeContent *string
	// madeHome is a home page made from a template alone.
	madeHome *wpsrc.Post
	menus    []menuSource
	// used are the block theme's posts that were converted.
	used map[*wpsrc.Post]bool
	// sections are the custom post types with a page that isn't a draft.
	// Hugo makes a list page at /<type>/ for each.
	sections map[string]bool

	// forms are the forms read so far, by site and ID, and formNames the names
	// they have.
	forms     map[string]*Form
	formNames map[string]bool
	// oldPages are the old site's pages read for their forms, by URL, and gone
	// says why a domain can't be reached.
	oldPages   map[string]oldPage
	gone       map[string]string
	pagesRead  int
	httpClient *http.Client
}

// linkRule is a redirect rule compiled the way the 404 script applies it:
// anchored at the start of the path, ignoring case.
type linkRule struct {
	re *regexp.Regexp
	to string
}

// BuildPlan loads every site and plans the whole conversion without writing.
func BuildPlan(args PlanArgs) (plan *Plan, err error) {
	var p *planner
	var domains, uploads []string

	plan = &Plan{
		SiteDir:   args.SiteDir,
		Settings:  args.Settings,
		Terms:     map[string]map[string]string{},
		Redirects: newRedirects(),
		Months:    map[string]bool{},
		Extended:  map[string]int{},

		ListShortcodes: map[string]bool{},
	}
	p = &planner{
		plan:       plan,
		linkMap:    map[string]string{},
		byPath:     map[string]*planned{},
		media:      map[string]*MediaRef{},
		metaKeys:   map[string]*metaKey{},
		mojibake:   map[string][]mojibakePost{},
		authors:    map[*SitePlan]int{},
		explicit:   explicitNames(args.Specs),
		pipeline:   args.Shortcodes,
		ctx:        args.Context,
		used:       map[*wpsrc.Post]bool{},
		emptyTerms: map[string]bool{},
		sections:   map[string]bool{},
		forms:      map[string]*Form{},
		formNames:  map[string]bool{},
		oldPages:   map[string]oldPage{},
		gone:       map[string]string{},
		httpClient: args.httpClient,
	}
	if p.ctx == nil {
		p.ctx = context.Background()
	}
	for _, spec := range args.Specs {
		var sp *SitePlan

		sp, err = loadSite(spec, args.Settings.ReadBuffer)
		if err != nil {
			goto end
		}
		plan.Sites = append(plan.Sites, sp)
		domains = append(domains, spec.Domains...)
		uploads = append(uploads, uploadsPath(sp))
	}
	p.hosts, err = newHosts(domains)
	if err != nil {
		goto end
	}
	p.homes = siteHomes(plan.Sites)
	p.mediaRE, err = newMediaMatcher(uploads)
	if err != nil {
		goto end
	}
	if len(plan.Sites) > 0 {
		p.planHome(plan.Sites[0])
		p.menus = p.findMenus(plan.Sites[0].Source.Site)
	}
	for _, sp := range plan.Sites {
		p.planPaths(sp)
	}
	for _, sp := range plan.Sites {
		err = p.addUserRedirects(sp)
		if err != nil {
			goto end
		}
	}
	for _, sp := range plan.Sites {
		p.redirectArchives(sp)
	}
	plan.Permalinks, err = p.planPermalinks()
	if err != nil {
		goto end
	}
	for _, e := range p.entries {
		p.convertEntry(e)
	}
	if plan.Permalinks.Used() && plan.Permalinks.Matched == 0 {
		plan.Permalinks.Action = PermalinksOff
		plan.Permalinks.Reason = "no post's URL fits the pattern " + plan.Permalinks.Pattern
	}
	for _, sp := range plan.Sites {
		p.redirectTerms(sp)
		p.planSidebars(sp)
	}
	err = p.planForms()
	if err != nil {
		goto end
	}
	p.redirectFeeds()
	p.finish()
	if p.homeSite != nil {
		p.reportSharedParts()
		err = p.planMenus()
		if err != nil {
			goto end
		}
		p.nameSidebarMenus()
	}
	p.planShortlinks()
	p.dropDraftIDs()
	p.coverage()
	p.listOldURLs()
end:
	return plan, err
}

// loadSite reads one site's sources.
func loadSite(spec *sitespec.Spec, readBuffer int64) (sp *SitePlan, err error) {
	var args wpsrc.LoadArgs

	args.ReadBuffer = readBuffer
	args.TablePrefix = spec.Sources.TablePrefix
	args.WXR, err = spec.Path(spec.Sources.WXR)
	if err != nil {
		goto end
	}
	args.Dump, err = spec.Path(spec.Sources.Dump)
	if err != nil {
		goto end
	}
	sp = &SitePlan{Spec: spec, IgnoredTypes: map[string]int{}}
	sp.Source, err = wpsrc.Load(args)
	if err != nil {
		err = WithErr(err, "site", spec.Key)
	}
end:
	return sp, err
}

// uploadsPath is the URL path a site's uploads are under.
func uploadsPath(sp *SitePlan) (p string) {
	p = sp.Spec.Sources.UploadsURLPath
	if p != "" {
		p = "/" + strings.Trim(p, "/") + "/"
		goto end
	}
	p = sp.Source.Site.UploadsURLPath()
end:
	return p
}

func (p *planner) problem(site, path, format string, args ...any) {
	p.plan.Problems = append(p.plan.Problems, Problem{Site: site, Path: path, Message: fmt.Sprintf(format, args...)})
}

func (p *planner) fatal(site, path, format string, args ...any) {
	p.plan.Problems = append(p.plan.Problems, Problem{Site: site, Path: path, Message: fmt.Sprintf(format, args...), Fatal: true})
}

// planPaths decides where every published item of a site goes, so links can
// be rewritten before any content is converted.
func (p *planner) planPaths(sp *SitePlan) {
	var site *wpsrc.Site
	var key string

	site = sp.Source.Site
	key = sp.Spec.Key
	p.plan.Redirects.IDs[key] = map[string]string{}
	for _, post := range site.SortedPosts() {
		switch {
		case post.Type == wpsrc.AttachmentType:
			p.planAttachment(sp, post)
		case post.Status != wpsrc.PublishStatus:
		case !sp.Spec.ConvertsType(post.Type) && p.used[post]:
		case !sp.Spec.ConvertsType(post.Type):
			sp.Ignored++
			sp.IgnoredTypes[post.Type]++
		default:
			p.planPost(sp, post)
		}
	}
	if sp == p.homeSite && p.madeHome != nil {
		p.planMadeHome(sp)
	}
	p.reportGuesses(sp)
}

// planMadeHome adds the home page made from the theme's front-page template,
// for a site that had no page there.
func (p *planner) planMadeHome(sp *SitePlan) {
	var e *planned

	e = &planned{site: sp, post: p.madeHome, wpPath: "/", path: "/", home: true}
	p.byPath[pathKey(e.path)] = e
	p.entries = append(p.entries, e)
}

// wpPath is the path WordPress served a post at.
func (p *planner) wpPath(site *wpsrc.Site, post *wpsrc.Post) (path string) {
	path = p.hosts.localPath(post.Link)
	if path != "" && !strings.Contains(path, "?") {
		path, _ = splitSuffix(path)
		goto end
	}
	path = permalink(site, post)
end:
	return path
}

func (p *planner) planPost(sp *SitePlan, post *wpsrc.Post) {
	var e *planned
	var key string
	var prev *planned
	var taken bool

	key = sp.Spec.Key
	e = &planned{site: sp, post: post}
	e.wpPath = p.wpPath(sp.Source.Site, post)
	if p.isHome(sp, post) {
		// WordPress redirected the page's own path to the home page.
		e.home = true
		e.wpPath = pagePath(sp.Source.Site, post)
	}
	e.item = sp.Spec.Item(post.ID, e.wpPath)
	if e.home && e.item == nil {
		e.item = sp.Spec.Item(post.ID, "/")
	}
	e.path = e.wpPath
	if e.home {
		e.path = "/"
	}
	if e.item != nil {
		switch e.item.Action {
		case sitespec.SkipAction:
			sp.Skipped++
			goto end
		case sitespec.RedirectAction:
			sp.Redirected++
			p.plan.Redirects.add(e.wpPath, e.item.To)
			p.plan.Redirects.IDs[key][strconv.Itoa(post.ID)] = e.item.To
			p.linkMap[pathKey(e.wpPath)] = e.item.To
			goto end
		case sitespec.DraftAction:
			e.draft = true
		}
		if e.item.URL != "" {
			e.path = "/" + strings.Trim(e.item.URL, "/") + "/"
			if e.path == "//" {
				e.path = "/"
			}
			e.home = e.path == "/"
		}
	}
	if e.path == e.wpPath && sp.Spec.Slugs.Redash && post.Type == wpsrc.PostType {
		e.path = p.redashed(sp, e)
	}
	e.postsPage = !e.home && p.isPostsPage(sp, post)
	if e.path == "/" && !e.home {
		sp.Skipped++
		p.problem(key, e.wpPath, "%s %q is the front page; skipped (add an item with url: to convert it)", post.Type, html.UnescapeString(post.Title))
		goto end
	}
	prev, taken = p.byPath[pathKey(e.path)]
	if taken && !canSettle(prev, e) {
		p.fatal(key, e.path, "both %s/%d and %s/%d would be at this path; give one an item with id: and url:, or action: skip",
			prev.site.Spec.Key, prev.post.ID, key, post.ID)
		goto end
	}
	if taken && !p.settleConflict(prev, e) {
		goto end
	}
	p.byPath[pathKey(e.path)] = e
	if e.path != e.wpPath && !e.lost {
		e.alias = append(e.alias, e.wpPath)
		p.linkMap[pathKey(e.wpPath)] = e.path
	}
	p.addOldSlugs(e)
	p.plan.Redirects.IDs[key][strconv.Itoa(post.ID)] = e.path
	p.entries = append(p.entries, e)
	if !e.draft && isCustomType(post.Type) {
		p.sections[post.Type] = true
	}
end:
	return
}

// redashed returns the dashed path for an undashed slug, or the path as is.
func (p *planner) redashed(sp *SitePlan, e *planned) (path string) {
	var dashed string

	path = e.path
	dashed = redash(e.wpPath, e.post.Title)
	if dashed == "" {
		goto end
	}
	path = dashed
	p.plan.Renames = append(p.plan.Renames, Rename{Site: sp.Spec.Key, Old: e.wpPath, New: dashed})
end:
	return path
}

// addOldSlugs keeps URLs from before a post's slug was edited working.
func (p *planner) addOldSlugs(e *planned) {
	var dir, alias string

	dir = e.wpPath[:strings.LastIndex(strings.TrimSuffix(e.wpPath, "/"), "/")+1]
	for _, old := range e.post.Meta["_wp_old_slug"] {
		if old == "" || old == e.post.Name {
			continue
		}
		alias = dir + old + "/"
		if pathKey(alias) == pathKey(e.path) {
			continue
		}
		e.alias = append(e.alias, alias)
		p.linkMap[pathKey(alias)] = e.path
	}
}

// planAttachment redirects an attachment page to its file and adds the
// file to the media to copy.
func (p *planner) planAttachment(sp *SitePlan, post *wpsrc.Post) {
	var file, page string

	if hasHiddenParent(sp.Source.Site, post) {
		return
	}
	file = p.attachmentFile(sp, post)
	if file == "" {
		return
	}
	p.plan.Redirects.IDs[sp.Spec.Key][strconv.Itoa(post.ID)] = file
	page = p.hosts.localPath(post.Link)
	if page == "" || strings.Contains(page, "?") || pathKey(page) == pathKey(file) {
		return
	}
	p.plan.Redirects.add(page, file)
	p.linkMap[pathKey(page)] = file
	// The attachment page now redirects to the file, so the file must exist.
	p.addMedia(file, sp)
}

// hasHiddenParent reports whether an attachment belongs to a post that is
// not published. WordPress showed its page to nobody, so nothing may link to
// the file from here.
func hasHiddenParent(site *wpsrc.Site, post *wpsrc.Post) bool {
	parent := site.Posts[post.Parent]
	return parent != nil && parent.Type != wpsrc.AttachmentType && parent.Status != wpsrc.PublishStatus
}

// attachmentFile is the URL path of an attachment's file.
func (p *planner) attachmentFile(sp *SitePlan, post *wpsrc.Post) (file string) {
	var attached string

	file = p.hosts.localPath(post.AttachmentURL)
	if file != "" {
		goto end
	}
	file = p.hosts.localPath(post.GUID)
	if file != "" && strings.Contains(file[strings.LastIndex(file, "/"):], ".") && !strings.Contains(file, "?") {
		goto end
	}
	file = ""
	attached = post.MetaValue("_wp_attached_file")
	if attached == "" {
		goto end
	}
	file = uploadsPath(sp) + strings.TrimPrefix(attached, "/")
end:
	return file
}

// ruleTarget follows the first redirect rule that matches path, and reports
// the result only when it lands on a converted or redirected path, so a link
// is never pointed at a page that does not exist.
func (p *planner) ruleTarget(path string) (target string, ok bool) {
	target, ok = p.applyRules(path)
	if !ok {
		goto end
	}
	_, ok = p.byPath[pathKey(target)]
	if !ok {
		target, ok = p.linkMap[pathKey(target)]
	}
end:
	return target, ok
}

// applyRules returns where the first matching redirect rule sends path.
func (p *planner) applyRules(path string) (target string, ok bool) {
	var m []string

	for _, r := range p.rules {
		m = r.re.FindStringSubmatch(path)
		if m == nil {
			continue
		}
		target = reDollarN.ReplaceAllStringFunc(r.to, func(ref string) (v string) {
			var n int

			n = int(ref[1] - '0')
			if n < len(m) {
				v = m[n]
			}
			return v
		})
		target = reSlashes.ReplaceAllString(target, "/")
		ok = true
		break
	}
	return target, ok
}

// newConverter is a converter for one post, or for a sidebar.
func (p *planner) newConverter(e *planned) (c *converter) {
	c = &converter{
		rewrite: p.rewriter(e.site),
		warn: func(format string, args ...any) {
			p.problem(e.site.Spec.Key, e.wpPath, format, args...)
		},
		planner: p,
		entry:   e,
		mapper:  &termMapper{spec: e.site.Spec, site: e.site.Source.Site, names: p.plan.Terms, explicit: p.explicit},
	}
	if p.pipeline != nil {
		c.ext = &extender{ctx: p.ctx, pipeline: p.pipeline, post: vjext.Post{ID: e.post.ID, Type: e.post.Type}, used: p.plan.Extended}
	}
	return c
}

// convertEntry builds one page.
func (p *planner) convertEntry(e *planned) {
	var page *Page
	var fm *frontMatter
	var post *wpsrc.Post
	var mapper *termMapper
	var rewrite func(string) string
	var c *converter
	var tms terms
	var key, desc, image string

	post = e.post
	key = e.site.Spec.Key
	rewrite = p.rewriter(e.site)
	c = p.newConverter(e)
	mapper = c.mapper
	page = &Page{
		Site:   key,
		ID:     post.ID,
		Type:   post.Type,
		WPPath: e.wpPath,
		Path:   e.path,
		Bundle: p.bundleDir(post.Type, underType(e)),
	}
	if e.home {
		page.Bundle = strings.Trim(p.plan.Settings.ContentDir, "/")
	}
	if e.postsPage {
		page.Bundle = strings.Trim(p.plan.Settings.PostsDir, "/")
	}
	page.List = e.home || e.postsPage
	page.Branch = page.List
	fm = newFrontMatter()
	fm.Set("title", pageTitle(post))
	fm.Set("date", wpLocalTime(post.DateGMT, post.Date))
	fm.Set("lastmod", lastmod(post))
	fm.Set("author", p.postAuthor(e))
	switch {
	case e.home:
	case p.usesPermalink(e, page.Bundle):
		p.plan.Permalinks.Matched++
	default:
		fm.Set("url", e.path)
	}
	desc = strings.TrimSpace(decodeEntities(stripTags(post.Excerpt)))
	// A WordPress excerpt does both jobs: the meta description, and the
	// summary on list pages (Hugo 0.134+ reads summary:).
	fm.Set("description", desc)
	fm.Set("summary", desc)
	image = p.featuredImage(e)
	if image != "" {
		fm.Set("images", []string{image})
		page.Featured = image
		p.addMedia(image, e.site)
	}
	p.copyMeta(e, fm)
	p.countMeta(e)
	p.checkEncoding(e)
	tms = mapper.postTerms(post, e.item)
	for _, tax := range tms.sorted() {
		fm.Set(tax, tms[tax])
	}
	if mapper.spec.Taxonomies[formatTaxonomy] == nil {
		fm.Set("post_format", postFormat(post))
	}
	fm.Set("aliases", e.alias)
	if e.draft {
		fm.Set("draft", true)
		e.site.Drafts++
	}
	fm.Set("wp_site", key)
	fm.Set("wp_id", post.ID)
	// Feed readers know each post by the GUID WordPress's feed gave it.
	if post.GUID != "" {
		fm.Set("wp_guid", post.GUID)
	}
	if post.Type != wpsrc.PostType {
		fm.Set("wp_type", post.Type)
	}
	page.Body = c.convertContent(p.contentOf(e))
	p.findShortcodes(e, c.unconverted)
	p.findDroppedBlocks(e, c.unconverted)
	if e.home && page.Body == "" {
		p.problem(key, e.path, "the front page is empty in the sources: WordPress showed what is in its theme's files, so the text of %s is yours to write", page.indexPath())
	}
	p.scanMedia(page.Body, e.site)
	if p.plan.Settings.Comments {
		page.Comments = comments(post, rewrite)
		fm.Set("wp_comments", len(page.Comments))
		e.site.Comments += len(page.Comments)
	}
	if e.item != nil {
		for k, v := range e.item.FrontMatter {
			fm.Set(k, v)
		}
	}
	page.frontMatter = fm
	// A month archive lists published posts only; a draft would leave it empty.
	if post.Type == wpsrc.PostType && !e.draft && len(post.Date) >= 7 {
		p.plan.Months[post.Date[:7]] = true
	}
	e.site.Converted++
	p.plan.Pages = append(p.plan.Pages, page)
}

// contentOf is the content WordPress showed for a post: its own, or what the
// theme's front-page template made of it.
func (p *planner) contentOf(e *planned) (content string) {
	content = e.post.Content
	if p.homeContent != nil && e.site == p.homeSite && (e.post == p.madeHome || p.isHome(e.site, e.post)) {
		content = *p.homeContent
	}
	return content
}

func pageTitle(post *wpsrc.Post) (title string) {
	title = strings.TrimSpace(decodeEntities(post.Title))
	if title == "" {
		title = "(untitled)"
	}
	return title
}

func lastmod(post *wpsrc.Post) (mod string) {
	mod = wpTime(post.Modified, "")
	if mod <= wpTime(post.DateGMT, post.Date) {
		mod = ""
	}
	return mod
}

// underType is a page's path with the type's name in place of the start its
// WordPress addresses had: /product/mug/ for the product at /shop/mug/.
func underType(e *planned) (path string) {
	var rest, base string
	var ok bool

	path = e.path
	if !isCustomType(e.post.Type) {
		goto end
	}
	base = e.site.Source.Site.Rewrites().Types[e.post.Type].Base
	if base == "" {
		goto end
	}
	rest, ok = strings.CutPrefix(path, "/"+base+"/")
	if ok && rest != "" {
		path = "/" + e.post.Type + "/" + rest
	}
end:
	return path
}

// bundleDir is where a page's bundle goes, relative to the site root.
func (p *planner) bundleDir(postType, path string) (dir string) {
	var s Settings

	s = p.plan.Settings
	switch postType {
	case wpsrc.PostType:
		dir = s.PostsDir
	case wpsrc.PageType:
		dir = s.PagesDir
	default:
		// A custom type's URLs usually start with its name, which the
		// section folder already says: /product/mug/ goes in product/mug.
		dir = s.ContentDir + "/" + postType
		path = strings.TrimPrefix(strings.Trim(path, "/"), postType+"/")
	}
	path = strings.Trim(path, "/")
	if postType != wpsrc.PostType && !s.NestedPages {
		// Hugo ignores pages inside another page's bundle, so a child page
		// goes beside its parent: /about/team/ in about-team. Its url:
		// keeps the old URL.
		path = strings.ReplaceAll(path, "/", "-")
	}
	dir = strings.TrimSuffix(dir, "/") + "/" + path
	return dir
}

// featuredImage is the URL path of a post's featured image, or "".
func (p *planner) featuredImage(e *planned) (image string) {
	var id int
	var att *wpsrc.Post
	var err error

	id, err = strconv.Atoi(e.post.MetaValue("_thumbnail_id"))
	if err != nil || id == 0 {
		goto end
	}
	att = e.site.Source.Site.Posts[id]
	if att == nil {
		p.problem(e.site.Spec.Key, e.wpPath, "featured image %d not found", id)
		goto end
	}
	image = p.attachmentFile(e.site, att)
end:
	return image
}

// finish sorts what the passes collected.
func (p *planner) finish() {
	var refs []*MediaRef

	sort.Slice(p.plan.Pages, func(i, j int) bool {
		return p.plan.Pages[i].Bundle < p.plan.Pages[j].Bundle
	})
	p.placeBundles()
	p.reportEncoding()
	p.plan.MetaKeys = p.sortedMetaKeys()
	sort.Slice(p.plan.Renames, func(i, j int) bool {
		return p.plan.Renames[i].Old < p.plan.Renames[j].Old
	})
	for _, ref := range p.media {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool {
		return refs[i].Path < refs[j].Path
	})
	p.plan.Media = refs
	p.plan.Redirects.resolveChains()
}

// placeBundles keeps every page where Hugo will find it. Two pages that
// flattening put in one folder get distinct folders (-2, -3, ...); with
// nested_pages, a page that has pages inside its folder becomes a section.
// Pages must be sorted by bundle.
func (p *planner) placeBundles() {
	var used map[string]bool
	var dir string

	used = map[string]bool{}
	for _, page := range p.plan.Pages {
		dir = page.Bundle
		for n := 2; used[dir]; n++ {
			dir = page.Bundle + "-" + strconv.Itoa(n)
		}
		page.Bundle = dir
		used[dir] = true
	}
	for i, page := range p.plan.Pages {
		if i+1 < len(p.plan.Pages) && strings.HasPrefix(p.plan.Pages[i+1].Bundle, page.Bundle+"/") {
			page.Branch = true
		}
	}
}
