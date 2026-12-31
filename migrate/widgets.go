package migrate

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// reWidgetID is a widget as a sidebar lists it, such as recent-posts-2.
var reWidgetID = regexp.MustCompile(`^(.+)-(\d+)$`)

// widgetNames are the names WordPress shows for its widgets that aren't just
// their key in words.
var widgetNames = map[string]string{
	"rss": "RSS", "nav_menu": "Navigation Menu", "custom_html": "Custom HTML",
	"media_image": "Image", "media_gallery": "Gallery", "media_audio": "Audio", "media_video": "Video",
}

// SidebarsPath is where the sidebars go, relative to the site root.
const SidebarsPath = "layouts/partials/valjean/sidebars/"

// Sidebar is a place in a classic theme that showed widgets.
type Sidebar struct {
	// Name is WordPress's name for it, such as sidebar-1.
	Name    string
	Widgets []*Widget
}

// Widget is one converted widget.
type Widget struct {
	// Kind is WordPress's name for this kind of widget, such as recent-posts.
	Kind  string
	Title string
	// Body is Markdown, which may call Hugo shortcodes, or else HTML.
	Body string
	HTML bool
	// menu is the slug of the WordPress menu it shows, until menus have names.
	menu string
	// label names the widget in a warning.
	label string
	site  string
}

// widgetTitles are the headings WordPress gives widgets without one.
var widgetTitles = map[string]string{
	"archives": "Archives", "categories": "Categories", "pages": "Pages",
	"recent-comments": "Recent Comments", "recent-posts": "Recent Posts", "tag_cloud": "Tags",
}

// widgetClasses are the CSS classes that aren't the widget's kind.
var widgetClasses = map[string]string{"archives": "widget_archive", "recent-posts": "widget_recent_entries"}

// reImgAlt is an image tag's alternative text.
var reImgAlt = regexp.MustCompile(`\salt="[^"]*"`)

// reSidebarName is what a file name can't hold.
var reSidebarName = regexp.MustCompile(`[^a-z0-9_-]+`)

// planSidebars converts the widgets a classic theme showed around every page
// and warns of those it can't. Only a dump records them. As with menus, a
// merged site gets the first site's.
func (p *planner) planSidebars(sp *SitePlan) {
	var site *wpsrc.Site
	var v any
	var sidebars, ids wpsrc.PHPArray
	var sidebar *Sidebar
	var w *Widget
	var id string
	var left []string
	var ok bool

	site = sp.Source.Site
	// A block theme shows none, though WordPress keeps the old theme's.
	if loadBlockTheme(site).used() {
		goto end
	}
	v, _ = wpsrc.ParsePHP(site.Options[wpsrc.SidebarsOption])
	sidebars, _ = v.(wpsrc.PHPArray)
	for _, item := range sidebars {
		if item.Key == "wp_inactive_widgets" || strings.HasPrefix(item.Key, "orphaned_widgets") {
			continue
		}
		ids, _ = item.Value.(wpsrc.PHPArray)
		sidebar = &Sidebar{Name: strings.Trim(reSidebarName.ReplaceAllString(strings.ToLower(item.Key), "-"), "-")}
		left = nil
		for _, one := range ids {
			id, ok = one.Value.(string)
			if !ok {
				continue
			}
			w = nil
			if sp == p.plan.Sites[0] {
				w = p.convertWidget(sp, sidebar, id)
			}
			if w == nil {
				left = append(left, widgetName(site, id))
				continue
			}
			w.label, w.site = widgetName(site, id), sp.Spec.Key
			sidebar.Widgets = append(sidebar.Widgets, w)
		}
		if len(sidebar.Widgets) > 0 {
			p.plan.Sidebars = append(p.plan.Sidebars, sidebar)
		}
		p.reportWidgets(sp.Spec.Key, item.Key, left)
	}
end:
	return
}

// reportWidgets warns of a sidebar's widgets that weren't converted.
func (p *planner) reportWidgets(site, sidebar string, names []string) {
	if len(names) > 0 {
		p.problem(site, "", "widgets left out of the WordPress theme's %s: %s", sidebar, strings.Join(names, ", "))
	}
}

// convertWidget converts one widget, or returns nil when Hugo or the sources
// have nothing to fill it with.
func (p *planner) convertWidget(sp *SitePlan, sidebar *Sidebar, id string) (w *Widget) {
	var m []string
	var v any
	var all, set wpsrc.PHPArray
	var c *converter
	var e *planned
	var content string

	m = reWidgetID.FindStringSubmatch(id)
	if m == nil {
		goto end
	}
	v, _ = wpsrc.ParsePHP(sp.Source.Site.Options[wpsrc.WidgetOptionPrefix+m[1]])
	all, _ = v.(wpsrc.PHPArray)
	set = all.Array(m[2])
	if set == nil {
		goto end
	}
	w = &Widget{Kind: m[1], Title: strings.TrimSpace(decodeEntities(set.Text("title")))}
	if w.Title == "" {
		w.Title = widgetTitles[w.Kind]
	}
	e = &planned{site: sp, post: &wpsrc.Post{}, wpPath: sidebar.Path(), path: sidebar.Path()}
	c = p.newConverter(e)
	switch w.Kind {
	case "recent-posts":
		w.Body = c.latestPosts(&block{attrs: map[string]any{
			"postsToShow": number(set, "number", 5), "displayPostDate": truthy(set, "show_date"),
		}})
	case "recent-comments":
		w.Body = c.latestComments(&block{attrs: map[string]any{
			"commentsToShow": number(set, "number", 5), "displayDate": false, "displayExcerpt": false,
		}})
	case "archives":
		w.Body = c.archives(&block{attrs: map[string]any{"showPostCounts": truthy(set, "count")}})
	case "categories":
		w.Body = c.categories(&block{attrs: map[string]any{"showPostCounts": truthy(set, "count")}})
	case "tag_cloud":
		w.Body = c.tagCloud(&block{attrs: map[string]any{
			"taxonomy": set.Text("taxonomy"), "showTagCounts": truthy(set, "count"),
		}})
	case "pages":
		w.Body = c.pageList(&block{attrs: map[string]any{"exclude": set.Text("exclude")}})
	case "nav_menu":
		w.menu = sp.Source.Site.TermSlugs[wpsrc.MenuTaxonomy][atoi(set.Text("nav_menu"))]
	case "text":
		content = set.Text("text")
		if !truthy(set, "filter") {
			content = htmlBlock(content)
		}
	case "custom_html":
		// Its classes and scripts are what makes it work, so it stays as it is.
		w.Body, w.HTML = strings.TrimSpace(c.rewriteLinks(set.Text("content"))), true
	case "block":
		content = set.Text("content")
	case "media_image":
		content = htmlBlock(c.imageWidget(set))
	case "media_gallery":
		content = htmlBlock(`[gallery ids="` + idText(set.Get("ids")) + `" columns="` + set.Text("columns") + `" size="` + set.Text("size") + `" link="` + set.Text("link_type") + `"]`)
	case "media_audio", "media_video":
		content = htmlBlock(c.playerWidget(set, strings.TrimPrefix(w.Kind, "media_")))
	}
	if content != "" {
		w.Body = c.convertContent(content)
		if onlyHeadings(w.Body) && len(emptyBlocks(content)) > 0 {
			w.Body = ""
		}
	}
	if w.Body == "" && w.menu == "" {
		w = nil
		goto end
	}
	p.findShortcodes(e, c.unconverted)
	p.findDroppedBlocks(e, c.unconverted)
	p.scanMedia(w.Body, sp)
end:
	return w
}

// htmlBlock marks HTML that WordPress showed as it is, without adding
// paragraphs.
func htmlBlock(html string) string {
	if strings.TrimSpace(html) != "" {
		html = "<!-- wp:html -->\n" + html + "\n<!-- /wp:html -->"
	}
	return html
}

// onlyHeadings reports whether nothing is left under a widget's headings.
func onlyHeadings(body string) (only bool) {
	only = true
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "#") {
			only = false
		}
	}
	return only
}

// imageWidget is the HTML of an Image widget.
func (c *converter) imageWidget(set wpsrc.PHPArray) (out string) {
	var att *wpsrc.Post
	var file, caption, link string
	var captioned bool

	att = c.entry.site.Source.Site.Posts[atoi(set.Text("attachment_id"))]
	file = c.fileOf(imageMedia, att)
	switch {
	case file != "":
		out = imageTag(att, file, cmp.Or(set.Text("size"), "medium"))
	case set.Text("url") != "":
		out = `<img src="` + esc(set.Text("url")) + `" alt="">`
	default:
		goto end
	}
	if set.Text("alt") != "" {
		out = reImgAlt.ReplaceAllLiteralString(out, ` alt="`+esc(set.Text("alt"))+`"`)
	}
	link = set.Text("link_url")
	if link != "" {
		out = `<a href="` + esc(link) + `">` + out + "</a>"
	}
	caption, captioned = set.Get("caption").(string)
	if !captioned && file != "" {
		caption = att.Excerpt
	}
	if caption != "" {
		out = `<figure class="wp-caption alignnone">` + out + `<figcaption class="wp-caption-text">` + caption + "</figcaption></figure>"
	}
end:
	return out
}

// playerWidget is an Audio or Video widget as the shortcode for one.
func (c *converter) playerWidget(set wpsrc.PHPArray, kind string) (out string) {
	var src string

	src = c.fileOf(kind, c.entry.site.Source.Site.Posts[atoi(set.Text("attachment_id"))])
	src = cmp.Or(src, set.Text("url"))
	if src != "" {
		out = "[" + kind + ` src="` + src + `"][/` + kind + "]"
	}
	return out
}

// idText is a list of IDs as a shortcode takes them.
func idText(v any) string {
	var ids []string
	var list wpsrc.PHPArray

	list, _ = v.(wpsrc.PHPArray)
	for i := range list {
		ids = append(ids, list.Text(list[i].Key))
	}
	return strings.Join(ids, ",")
}

// number is a whole-number setting as a block's attributes hold them.
func number(set wpsrc.PHPArray, key string, standard int) float64 {
	return float64(cmp.Or(atoi(set.Text(key)), standard))
}

// truthy reports whether PHP takes a setting as on.
func truthy(set wpsrc.PHPArray, key string) (on bool) {
	switch v := set.Get(key).(type) {
	case bool:
		on = v
	case int:
		on = v != 0
	case string:
		on = v != "" && v != "0"
	}
	return on
}

// nameSidebarMenus fills in the widgets that show a menu, once the menus have
// their names in Hugo. A widget whose menu has no entries is left out.
func (p *planner) nameSidebarMenus() {
	var kept []*Sidebar

	for _, sidebar := range p.plan.Sidebars {
		var widgets []*Widget
		var left []string
		var site string

		for _, w := range sidebar.Widgets {
			if w.menu != "" && p.menuNames[w.menu] == "" {
				left, site = append(left, w.label), w.site
				continue
			}
			if w.menu != "" {
				p.plan.ListShortcodes["menu"] = true
				w.Body = `{{< valjean/menu name=` + strconv.Quote(p.menuNames[w.menu]) + ` >}}`
			}
			widgets = append(widgets, w)
		}
		p.reportWidgets(site, sidebar.Name, left)
		sidebar.Widgets = widgets
		if len(widgets) > 0 {
			kept = append(kept, sidebar)
		}
	}
	p.plan.Sidebars = kept
}

// Path is the sidebar's partial, relative to the site root.
func (s *Sidebar) Path() string {
	return SidebarsPath + s.Name + ".html"
}

// Include is the line that shows the sidebar in a Hugo layout.
func (s *Sidebar) Include() string {
	return `{{ partial "` + strings.TrimPrefix(s.Path(), "layouts/partials/") + `" . }}`
}

// Text is the sidebar's partial. Its widgets stay Markdown, which is easy to
// edit and can call the shortcodes that stand in for WordPress's lists.
func (s *Sidebar) Text() string {
	var b strings.Builder
	var body string

	b.WriteString("{{- /* Added by valjean: the widgets of the WordPress theme's " + s.Name + ".\n" +
		"To show them, add this to your theme's layout:\n  " + s.Include() + "\n" +
		"valjean never overwrites this file, so edit it freely. The text between\n" +
		"backticks is Markdown, or HTML where it ends in safeHTML. */ -}}\n")
	for _, w := range s.Widgets {
		b.WriteString(`<section class="widget ` + cmp.Or(widgetClasses[w.Kind], "widget_"+strings.ReplaceAll(w.Kind, "-", "_")) + `">` + "\n")
		if w.Title != "" && w.Kind != "block" {
			b.WriteString(`<h2 class="widget-title">` + strings.ReplaceAll(esc(w.Title), "{{", `{{ "{{" }}`) + "</h2>\n")
		}
		body = "`\n" + strings.TrimSpace(w.Body) + "\n`"
		if strings.Contains(w.Body, "`") {
			// A Go template's plain string can't hold a backtick.
			body = strconv.Quote(strings.TrimSpace(w.Body))
		}
		if w.HTML {
			b.WriteString("{{ " + body + " | safeHTML }}\n</section>\n")
			continue
		}
		b.WriteString(`{{ site.Home.RenderString (dict "display" "block") ` + body + " }}\n</section>\n")
	}
	return b.String()
}

// writeSidebars adds the sidebars, except one the site already has, which may
// hold the user's edits.
func (plan *Plan) writeSidebars(result *WriteResult) (err error) {
	var exists bool

	for _, sidebar := range plan.Sidebars {
		exists, err = plan.file(sidebar.Path()).Exists()
		if err != nil {
			goto end
		}
		if exists {
			continue
		}
		err = plan.writeOutput(result, sidebar.Path(), []byte(sidebar.Text()))
		if err != nil {
			goto end
		}
	}
end:
	return err
}

// widgetName describes a widget by its kind and its title or text.
func widgetName(site *wpsrc.Site, id string) (name string) {
	var m []string
	var v any
	var all, settings wpsrc.PHPArray
	var ok bool
	var text string

	name = id
	m = reWidgetID.FindStringSubmatch(id)
	if m == nil {
		goto end
	}
	v, _ = wpsrc.ParsePHP(site.Options[wpsrc.WidgetOptionPrefix+m[1]])
	all, _ = v.(wpsrc.PHPArray)
	settings = all.Array(m[2])
	if m[1] == "block" {
		name = blockWidgetName(settings.Text("content"))
		goto end
	}
	name, ok = widgetNames[m[1]]
	if !ok {
		name = humanize(m[1])
	}
	for _, key := range []string{"title", "text", "content"} {
		text = plainText(settings.Text(key))
		if text != "" {
			name += fmt.Sprintf(" %q", shorten(text))
			break
		}
	}
end:
	return name
}

// blockWidgetName names the blocks WordPress filled in, or else quotes what a
// block widget says.
func blockWidgetName(content string) (name string) {
	var text string

	name = strings.Join(emptyBlocks(content), " and ")
	text = plainText(content)
	switch {
	case name != "":
	case text != "":
		name = fmt.Sprintf("Block %q", shorten(text))
	default:
		name = "Block"
	}
	return name
}

// emptyBlocks names the blocks that hold nothing, since WordPress filled them
// in.
func emptyBlocks(content string) (names []string) {
	var walk func(blocks []*block)

	walk = func(blocks []*block) {
		for _, b := range blocks {
			if b.empty {
				names = append(names, humanize(b.name[strings.LastIndex(b.name, "/")+1:]))
			}
			walk(b.children)
		}
	}
	walk(parseBlocks(content))
	return names
}

// shorten cuts text to what a warning quotes.
func shorten(text string) string {
	var r []rune

	r = []rune(text)
	if len(r) > excerptLen {
		text = string(r[:excerptLen]) + "…"
	}
	return text
}
