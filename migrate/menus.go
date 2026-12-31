package migrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

// menusMarker starts the block valjean appends, so a later run knows the
// block is its own.
const menusMarker = "# Added by valjean: WordPress menus."

// Names Hugo themes look for menus by.
const (
	mainMenu   = "main"
	footerMenu = "footer"
)

var (
	// reMenusKey finds any menus setting in TOML ([menus], [[menu.main]],
	// [languages.en.menus]) or YAML (menus:).
	reMenusKey = regexp.MustCompile(`(?m)^\s*(?:\[\[?[^\]\n]*\bmenus?\b|menus?\s*[=:])`)
	// reMenuName is a menu name that needs no quotes in TOML or YAML.
	reMenuName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

// HugoMenus is the plan for the Hugo config's menus.
type HugoMenus struct {
	// Action is what happens to the Hugo config, as for its permalinks.
	Action PermalinksAction
	Menus  []Menu
	// ConfigFile is the Hugo config file, relative to the site, if found.
	ConfigFile string
	// Reason says why the action is manual.
	Reason string
}

// Menu is one Hugo menu.
type Menu struct {
	Name  string
	Links []MenuLink
}

// MenuLink is one entry of a Hugo menu.
type MenuLink struct {
	Name string
	// PageRef is the converted page it links to; URL is any other target.
	PageRef string
	URL     string
	// Identifier is set when another entry needs it to tell this one apart.
	Identifier string
	// Parent is the identifier of the entry this one is under.
	Parent string
	Weight int
}

// Block is the config text that sets the menus, in the config's format.
func (h *HugoMenus) Block() string {
	var b strings.Builder

	b.WriteString(menusMarker + "\n")
	if isYAMLConfig(h.ConfigFile) {
		b.WriteString("menus:\n")
	}
	for _, m := range h.Menus {
		if isYAMLConfig(h.ConfigFile) {
			fmt.Fprintf(&b, "  %s:\n", m.Name)
		}
		for _, link := range m.Links {
			link.write(&b, m.Name, isYAMLConfig(h.ConfigFile))
		}
	}
	return b.String()
}

func (l MenuLink) write(b *strings.Builder, menu string, yaml bool) {
	var lead, sep string

	lead, sep = "  ", " = "
	if yaml {
		lead, sep = "    - ", ": "
	}
	if !yaml {
		fmt.Fprintf(b, "[[menus.%s]]\n", menu)
	}
	for _, field := range [][2]string{
		{"name", l.Name}, {"pageRef", l.PageRef}, {"url", l.URL},
		{"identifier", l.Identifier}, {"parent", l.Parent},
	} {
		if field[1] == "" {
			continue
		}
		b.WriteString(lead + field[0] + sep + quoted(field[1]) + "\n")
		if yaml {
			lead = "      "
		}
	}
	b.WriteString(lead + "weight" + sep + strconv.Itoa(l.Weight) + "\n")
}

// quoted is a string as both TOML and YAML read it, which JSON's strings are.
func quoted(s string) string {
	var buf bytes.Buffer
	var enc *json.Encoder

	enc = json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	// Encoding a string to a buffer can't fail.
	_ = enc.Encode(s)
	return strings.TrimSpace(buf.String())
}

// menuSource is one WordPress navigation menu a theme's template shows.
type menuSource struct {
	content string
	// items are a classic theme's menu, which has no block content.
	items []*wpsrc.Post
	slug  string
	area  string
	// key is what the site file calls the menu: its slug, or for one typed
	// into a template, which has none, the area.
	key string
	// places are where a classic theme showed it.
	places []string
}

// findMenus lists a classic theme's menus, or the ones a block theme's
// header, footer and other parts and templates show, each once. When no
// header was edited, the theme's own shows the newest menu, as WordPress does.
func (p *planner) findMenus(site *wpsrc.Site) (menus []menuSource) {
	var seen map[*wpsrc.Post]bool
	var newest *wpsrc.Post
	var hasHeader bool
	var byArea map[string][]menuSource
	var scan func(content, area string)

	if !p.theme.used() && hasClassicMenu(site) {
		// WordPress leaves a block menu behind when a site goes back to a
		// classic theme.
		menus = p.classicMenus(site)
		goto end
	}
	for _, post := range site.SortedPosts() {
		if post.Type == navigationType && post.Status == wpsrc.PublishStatus && (newest == nil || post.Date >= newest.Date) {
			newest = post
		}
	}
	seen = map[*wpsrc.Post]bool{}
	byArea = map[string][]menuSource{}
	scan = func(content, area string) {
		replaceBlocks(content, func(b *block) (text string, ok bool) {
			var nav *wpsrc.Post
			var src menuSource

			if b.name != "navigation" {
				goto end
			}
			ok = true
			src = menuSource{content: b.inner(content), area: area}
			if src.content == "" {
				nav = newest
				if b.number("ref") != 0 {
					nav = site.Posts[b.number("ref")]
				}
				if nav == nil || nav.Type != navigationType || nav.Status != wpsrc.PublishStatus || seen[nav] {
					goto end
				}
				seen[nav] = true
				p.used[nav] = true
				src.content, src.slug = nav.Content, nav.Name
			}
			byArea[area] = append(byArea[area], src)
		end:
			return text, ok
		})
	}
	for _, slug := range p.theme.partSlugs {
		part := p.theme.parts[slug]
		area := partArea(part)
		hasHeader = hasHeader || area == headerArea
		scan(part.Content, area)
	}
	for _, slug := range sortedKeys(p.theme.templates) {
		scan(p.theme.templates[slug].Content, "")
	}
	if !hasHeader && newest != nil && !seen[newest] {
		p.used[newest] = true
		byArea[headerArea] = append(byArea[headerArea], menuSource{content: newest.Content, slug: newest.Name, area: headerArea})
	}
	menus = append(append(byArea[headerArea], byArea[""]...), byArea[footerArea]...)
end:
	keyMenus(menus)
	return menus
}

// keyMenus gives each menu a key of its own.
func keyMenus(menus []menuSource) {
	var taken map[string]bool

	taken = map[string]bool{}
	for i := range menus {
		if menus[i].slug != "" {
			menus[i].key = freeName(menus[i].slug, taken)
		}
	}
	for i := range menus {
		if menus[i].slug == "" {
			menus[i].key = freeName(firstText(menus[i].area, "menu"), taken)
		}
	}
}

// nameMenus names each menu as chosen in the site file, by key; a header's
// or footer's only one as Hugo themes expect, unless another has that name;
// and any other by its WordPress slug.
func nameMenus(menus []menuSource, chosen map[string]string) (names []string) {
	var taken map[string]bool
	var perArea map[string]int

	taken, perArea = map[string]bool{}, map[string]int{}
	for _, src := range menus {
		perArea[src.area]++
		if chosen[src.key] != "" {
			taken[chosen[src.key]] = true
		}
	}
	for _, src := range menus {
		name := chosen[src.key]
		if name == "" {
			only := perArea[src.area] == 1 && !taken[menuName(src, true)]
			name = freeName(menuName(src, only), taken)
		}
		names = append(names, name)
	}
	return names
}

func sortedKeys(m map[string]*wpsrc.Post) (keys []string) {
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// partArea is headerArea, footerArea or "" for a template part.
func partArea(part *wpsrc.Post) (area string) {
	area = termOf(part, areaTaxonomy)
	if area == "" {
		area = part.Name
	}
	if !isSharedPart(area) {
		area = ""
	}
	return area
}

func hasClassicMenu(site *wpsrc.Site) (has bool) {
	for _, post := range site.Posts {
		if post.Type == menuItemType {
			has = true
			break
		}
	}
	return has
}

// planMenus turns the WordPress menus into Hugo menus. It runs once
// every page has its final folder, which the menus refer to.
func (p *planner) planMenus() (err error) {
	var h *HugoMenus
	var b *menuBuilder
	var text string
	var chosen map[string]string
	var dropped map[string]bool
	var built []menuSource
	var gone []string

	h = &HugoMenus{Action: PermalinksOff}
	p.plan.Menus = h
	b = newMenuBuilder(p)
	chosen, dropped = p.homeSite.Spec.MenuNames()
	p.reportUnknownMenus()
	for _, src := range p.menus {
		if dropped[src.key] {
			continue
		}
		items := b.items(parseBlocks(src.content))
		if src.items != nil {
			items = b.classicItems(src.items)
		}
		if len(b.gone) > 0 {
			gone = append(gone, src.key+": "+strings.Join(b.gone, ", "))
			b.gone = nil
		}
		links := b.build(items)
		if len(links) == 0 {
			continue
		}
		built = append(built, src)
		h.Menus = append(h.Menus, Menu{Links: links})
	}
	if len(b.dropped) > 0 {
		p.problem(b.key, "", "menu entries left out, since no converted page is in the category, tag or other term they list: %s", strings.Join(b.dropped, ", "))
	}
	if len(gone) > 0 {
		p.problem(b.key, "", "menu entries left out, since what they link to is private, a draft, deleted or skipped, by menu: %s", strings.Join(gone, "; "))
	}
	if len(h.Menus) == 0 {
		goto end
	}
	p.menuNames = map[string]string{}
	for i, name := range nameMenus(built, chosen) {
		h.Menus[i].Name = name
		p.menuNames[built[i].slug] = name
	}
	h.Action = PermalinksManual
	h.ConfigFile, text, h.Reason, err = p.plan.findHugoConfig()
	if err != nil {
		goto end
	}
	if h.Reason != "" {
		p.reportNoMainMenu(built, chosen)
		goto end
	}
	switch {
	case strings.Contains(text, h.Block()):
		h.Action = PermalinksPresent
	case strings.Contains(text, menusMarker):
		h.Reason = h.ConfigFile + " has menus from an earlier run, edited or out of date"
	case reMenusKey.MatchString(text):
		h.Reason = h.ConfigFile + " already sets menus"
	default:
		h.Action = PermalinksAppend
		p.reportNoMainMenu(built, chosen)
	}
end:
	return err
}

// reportUnknownMenus says which menus the site file names that the site lacks.
func (p *planner) reportUnknownMenus() {
	var has map[string]bool
	var unknown, keys []string

	has = map[string]bool{}
	for _, src := range p.menus {
		has[src.key] = true
		keys = append(keys, src.key)
	}
	for key := range p.homeSite.Spec.Menus {
		if !has[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		goto end
	}
	sort.Strings(unknown)
	p.problem(p.homeSite.Spec.Key, "", "menus: in the site file lists menus this site doesn't have: %s; it has: %s",
		strings.Join(unknown, ", "), firstText(strings.Join(keys, ", "), "none"))
end:
	return
}

// reportNoMainMenu asks for a main menu when valjean can't tell which it is,
// unless the user already chose other names, as for a theme with its own. Its
// caller leaves out a Hugo config that has menus: the user has seen to them.
func (p *planner) reportNoMainMenu(built []menuSource, chosen map[string]string) {
	var list []string

	for i, name := range nameMenus(built, nil) {
		m := p.plan.Menus.Menus[i]
		if m.Name == mainMenu || chosen[built[i].key] != "" && chosen[built[i].key] != name {
			goto end
		}
		if m.Name != footerMenu {
			list = append(list, fmt.Sprintf("%s (%d)", built[i].key, len(m.Links)))
		}
	}
	if len(list) == 0 {
		goto end
	}
	p.problem(p.homeSite.Spec.Key, "", "no menu is named main, the one most Hugo themes show; to pick one, set it to main under menus: in the site file: %s",
		strings.Join(list, ", "))
end:
	return
}

// starterMenus lists a site's menus for its site file.
func starterMenus(site *wpsrc.Site) (list []sitespec.StarterMenu) {
	var p *planner
	var menus []menuSource
	var counts []int
	var n int

	p = &planner{used: map[*wpsrc.Post]bool{}, theme: loadBlockTheme(site)}
	for _, src := range p.findMenus(site) {
		n = len(src.items)
		if src.items == nil {
			n = countEntries(site, parseBlocks(src.content))
		}
		if n > 0 {
			menus, counts = append(menus, src), append(counts, n)
		}
	}
	for i, name := range nameMenus(menus, nil) {
		list = append(list, sitespec.StarterMenu{Slug: menus[i].key, Name: name, Entries: counts[i], Places: menus[i].places})
	}
	return list
}

// countEntries is about how many entries a block menu has. A Page List block
// counts the published pages directly under its parent.
func countEntries(site *wpsrc.Site, blocks []*block) (n int) {
	for _, bl := range blocks {
		switch bl.name {
		case "navigation-link", "navigation-submenu", "home-link":
			n++
		case "page-list":
			for _, post := range site.Posts {
				if post.Type == wpsrc.PageType && post.Status == wpsrc.PublishStatus && post.Parent == bl.number("parentPageID") {
					n++
				}
			}
		}
		n += countEntries(site, bl.children)
	}
	return n
}

// menuName names a menu: a header's or footer's only one as Hugo themes
// expect, any other by its WordPress slug.
func menuName(src menuSource, only bool) (name string) {
	switch {
	case only && src.area == headerArea:
		name = mainMenu
	case only && src.area == footerArea:
		name = footerMenu
	case reMenuName.MatchString(src.slug):
		name = src.slug
	default:
		name = "menu"
	}
	return name
}

// freeName returns name, or name-2 and so on, whichever isn't taken yet, and
// takes it.
func freeName(name string, taken map[string]bool) (free string) {
	free = name
	for n := 2; taken[free]; n++ {
		free = name + "-" + strconv.Itoa(n)
	}
	taken[free] = true
	return free
}

// menuItem is a menu entry with the ones under it, before it is flattened.
type menuItem struct {
	link     MenuLink
	children []*menuItem
}

// menuBuilder turns WordPress menus into menu entries.
type menuBuilder struct {
	planner *planner
	key     string
	site    *wpsrc.Site
	rewrite func(string) string
	// refs maps a converted page's path key to its Hugo page path.
	refs map[string]string
	// pages are the published pages under each parent, in WordPress's order.
	pages map[int][]*wpsrc.Post
	// dropped are the labels of entries for categories no page uses.
	dropped []string
	// gone are the labels of entries for what visitors can't see.
	gone []string
}

func newMenuBuilder(p *planner) (b *menuBuilder) {
	var ref, content string
	var ok bool

	b = &menuBuilder{
		planner: p,
		key:     p.homeSite.Spec.Key,
		site:    p.homeSite.Source.Site,
		rewrite: p.rewriter(p.homeSite),
		refs:    map[string]string{},
		pages:   map[int][]*wpsrc.Post{},
	}
	content = strings.Trim(p.plan.Settings.ContentDir, "/")
	for _, page := range p.plan.Pages {
		ref, ok = strings.CutPrefix(page.Bundle, content)
		// A menu can't refer to a draft: Hugo doesn't build it.
		if !ok || page.frontMatter.Get("draft") == true {
			continue
		}
		b.refs[pathKey(page.Path)] = "/" + strings.Trim(ref, "/")
	}
	for _, post := range b.site.SortedPosts() {
		if post.Type == wpsrc.PageType && post.Status == wpsrc.PublishStatus {
			b.pages[post.Parent] = append(b.pages[post.Parent], post)
		}
	}
	for _, pages := range b.pages {
		sort.SliceStable(pages, func(i, j int) bool {
			if pages[i].MenuOrder != pages[j].MenuOrder {
				return pages[i].MenuOrder < pages[j].MenuOrder
			}
			return strings.ToLower(pages[i].Title) < strings.ToLower(pages[j].Title)
		})
	}
	return b
}

// build flattens one menu's entries, each parent before its children.
func (b *menuBuilder) build(items []*menuItem) (links []MenuLink) {
	var names map[string]int
	var ids map[string]bool
	var count, flatten func(items []*menuItem, parent string)

	names, ids = map[string]int{}, map[string]bool{}
	count = func(items []*menuItem, _ string) {
		for _, it := range items {
			names[it.link.Name]++
			count(it.children, "")
		}
	}
	count(items, "")
	flatten = func(items []*menuItem, parent string) {
		for _, it := range items {
			it.link.Parent = parent
			it.link.Weight = len(links) + 1
			// Hugo tells entries apart by name when they have no identifier.
			if len(it.children) > 0 || names[it.link.Name] > 1 {
				it.link.Identifier = freeName(menuID(it.link.Name), ids)
			}
			links = append(links, it.link)
			flatten(it.children, it.link.Identifier)
		}
	}
	flatten(items, "")
	return links
}

func menuID(name string) (id string) {
	id = strings.Trim(reTitleChars.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if id == "" {
		id = "item"
	}
	return id
}

func (b *menuBuilder) items(blocks []*block) (items []*menuItem) {
	var it *menuItem

	for _, bl := range blocks {
		switch bl.name {
		case "navigation-link", "navigation-submenu":
			before := len(b.dropped)
			it = b.linkItem(bl)
			if it == nil && len(b.dropped) > before {
				items = append(items, b.items(bl.children)...)
			}
			if it == nil {
				continue
			}
			it.children = b.items(bl.children)
			items = append(items, it)
		case "home-link":
			it = b.item(firstText(bl.text("label"), "Home"), "/")
			items = append(items, it)
		case "page-list":
			items = append(items, b.pageItems(bl.number("parentPageID"), map[int]bool{})...)
		default:
			items = append(items, b.items(bl.children)...)
		}
	}
	return items
}

// linkItem is a link's entry, or nil for a link to a post that isn't
// published or converted, which WordPress left out too.
func (b *menuBuilder) linkItem(bl *block) (it *menuItem) {
	var target, name string
	var post *wpsrc.Post

	name = bl.text("label")
	target = b.rewrite(bl.text("url"))
	if bl.text("kind") == "post-type" && bl.number("id") != 0 {
		// WordPress takes a post's URL from its ID; url: may be out of date.
		post = b.site.Posts[bl.number("id")]
		target = b.postTarget(post)
		if target == "" {
			b.leaveOut(name, post, bl.number("id"))
			goto end
		}
	}
	if menuText(name) == "" && post != nil {
		name = post.Title
	}
	it = b.item(name, target)
end:
	return it
}

// leaveOut notes an entry whose post or term is private, a draft or missing.
func (b *menuBuilder) leaveOut(name string, post *wpsrc.Post, id int) {
	name = menuText(name)
	if name == "" && post != nil {
		name = menuText(post.Title)
	}
	b.gone = append(b.gone, firstText(name, "ID "+strconv.Itoa(id)))
}

// postTarget is where a post a menu links to is now, its old URL when the
// site file leaves out its type, or "" for a post that is missing or that
// WordPress or the site file keeps from visitors.
func (b *menuBuilder) postTarget(post *wpsrc.Post) (target string) {
	var ok bool

	if post == nil {
		goto end
	}
	target, ok = b.planner.plan.Redirects.IDs[b.key][strconv.Itoa(post.ID)]
	if ok {
		goto end
	}
	if post.Status == wpsrc.PublishStatus && !b.planner.homeSite.Spec.ConvertsType(post.Type) {
		target = b.planner.wpPath(b.site, post)
	}
end:
	return target
}

// item is an entry for a path of the new site, an old path that redirects or
// another site's URL; or nil for the page of a category nothing uses.
func (b *menuBuilder) item(name, target string) (it *menuItem) {
	var ref string
	var ok bool

	name = firstText(menuText(name), target)
	if strings.HasPrefix(target, "/") && b.planner.emptyTerms[pathKey(target)] {
		b.dropped = append(b.dropped, name)
		goto end
	}
	it = &menuItem{link: MenuLink{Name: name}}
	if target == "" {
		target = "#"
	}
	if strings.HasPrefix(target, "/") {
		// Link straight to where an old URL, such as a category's, went.
		target = firstText(b.planner.plan.Redirects.Exact[pathKey(target)], target)
	}
	if strings.HasPrefix(target, "/") {
		ref, ok = b.refs[pathKey(target)]
	}
	if target == "/" {
		// Hugo always has a home page, whether or not valjean wrote it.
		ref, ok = "/", true
	}
	if ok {
		it.link.PageRef = ref
		goto end
	}
	it.link.URL = target
end:
	return it
}

// pageItems lists the published pages under a parent, as a Page List block
// showed them.
func (b *menuBuilder) pageItems(parent int, seen map[int]bool) (items []*menuItem) {
	var target string
	var it *menuItem
	var ok bool

	if seen[parent] {
		goto end
	}
	seen[parent] = true
	for _, post := range b.pages[parent] {
		target, ok = b.planner.plan.Redirects.IDs[b.key][strconv.Itoa(post.ID)]
		if !ok {
			continue
		}
		it = b.item(post.Title, target)
		if it == nil {
			continue
		}
		it.children = b.pageItems(post.ID, seen)
		items = append(items, it)
	}
end:
	return items
}

// menuText is a label as plain text; WordPress lets one hold markup.
func menuText(label string) string {
	return strings.Join(strings.Fields(decodeEntities(stripTags(label))), " ")
}

func firstText(values ...string) (out string) {
	for _, v := range values {
		if v != "" {
			out = v
			break
		}
	}
	return out
}

// writeMenus appends the menus to the Hugo config when planned.
func (plan *Plan) writeMenus(result *WriteResult) (err error) {
	if plan.Menus == nil || plan.Menus.Action != PermalinksAppend {
		goto end
	}
	err = plan.appendHugoConfig(plan.Menus.ConfigFile, plan.Menus.Block())
	if err != nil {
		goto end
	}
	result.MenusAdded = true
	if !containsStr(result.Files, plan.Menus.ConfigFile) {
		result.Files = append(result.Files, plan.Menus.ConfigFile)
	}
end:
	return err
}
