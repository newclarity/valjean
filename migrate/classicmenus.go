package migrate

import (
	"sort"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// menuItemType is the post type of one entry of a classic menu.
const menuItemType = "nav_menu_item"

// Postmeta of a menu entry, and the kinds of thing it can link to.
const (
	menuItemKind     = "_menu_item_type"
	menuItemObject   = "_menu_item_object"
	menuItemObjectID = "_menu_item_object_id"
	menuItemParent   = "_menu_item_menu_item_parent"
	menuItemURL      = "_menu_item_url"

	postMenuItem    = "post_type"
	termMenuItem    = "taxonomy"
	archiveMenuItem = "post_type_archive"
)

// mainLocations are words in the names themes give the place of their main
// menu, the surest first.
var mainLocations = []string{"primary", "main", "header", "top", "menu-1"}

// otherLocations are words in the names of places for other menus. Phones
// usually get the main menu again.
var otherLocations = []string{footerMenu, "social", "mobile"}

// classicMenus lists the menus made in Appearance → Menus that have entries:
// the main one, the others by slug, then the footer's.
func (p *planner) classicMenus(site *wpsrc.Site) (menus []menuSource) {
	var bySlug map[string][]*wpsrc.Post
	var slugs []string
	var mainSlug, footSlug string
	var locations map[string]string
	var order map[string]int

	bySlug = map[string][]*wpsrc.Post{}
	for _, post := range site.SortedPosts() {
		if post.Type != menuItemType || post.Status != wpsrc.PublishStatus {
			continue
		}
		for _, ref := range post.Terms {
			if ref.Taxonomy != wpsrc.MenuTaxonomy {
				continue
			}
			if bySlug[ref.Slug] == nil {
				slugs = append(slugs, ref.Slug)
			}
			bySlug[ref.Slug] = append(bySlug[ref.Slug], post)
			p.used[post] = true
		}
	}
	locations = site.MenuLocations()
	mainSlug, footSlug = menuPlaces(locations, bySlug)
	if len(slugs) == 1 && footSlug == "" {
		mainSlug = slugs[0]
	}
	order = map[string]int{mainSlug: -1, footSlug: 1}
	sort.Slice(slugs, func(i, j int) bool {
		if order[slugs[i]] != order[slugs[j]] {
			return order[slugs[i]] < order[slugs[j]]
		}
		return slugs[i] < slugs[j]
	})
	for _, slug := range slugs {
		src := menuSource{items: bySlug[slug], slug: slug}
		switch slug {
		case mainSlug:
			src.area = headerArea
		case footSlug:
			src.area = footerArea
		}
		for name, shown := range locations {
			if shown == slug {
				src.places = append(src.places, name)
			}
		}
		sort.Strings(src.places)
		menus = append(menus, src)
	}
	return menus
}

// menuPlaces picks a theme's main and footer menus by the names of the
// places it shows them; of places named alike, the one with the biggest
// menu. Either is "" when no name tells.
func menuPlaces(locations map[string]string, menus map[string][]*wpsrc.Post) (mainSlug, footSlug string) {
	var names, rest []string

	for name, slug := range locations {
		if menus[slug] != nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if !containsAny(name, otherLocations) {
			rest = append(rest, name)
		}
	}
	for _, word := range mainLocations {
		for _, name := range rest {
			// A place left over from an older theme often has a small menu.
			if containsAny(name, []string{word}) && len(menus[locations[name]]) > len(menus[mainSlug]) {
				mainSlug = locations[name]
			}
		}
		if mainSlug != "" {
			break
		}
	}
	if mainSlug == "" && len(rest) == 1 {
		mainSlug = locations[rest[0]]
	}
	for _, name := range names {
		if footSlug == "" && containsAny(name, []string{footerMenu}) && locations[name] != mainSlug {
			footSlug = locations[name]
		}
	}
	return mainSlug, footSlug
}

func containsAny(s string, words []string) (found bool) {
	s = strings.ToLower(s)
	for _, w := range words {
		if strings.Contains(s, w) {
			found = true
			break
		}
	}
	return found
}

// classicItems turns a classic menu's posts into entries, in menu order. An
// entry whose parent is gone moves to the top level, as in WordPress.
func (b *menuBuilder) classicItems(posts []*wpsrc.Post) (items []*menuItem) {
	var byID map[int]*menuItem
	var leftOut map[int]int
	var parent *menuItem
	var it *menuItem
	var dropped, parentID int

	posts = append([]*wpsrc.Post(nil), posts...)
	sort.SliceStable(posts, func(i, j int) bool {
		return posts[i].MenuOrder < posts[j].MenuOrder
	})
	byID = map[int]*menuItem{}
	// leftOut has the parent of each entry whose category no page uses.
	leftOut = map[int]int{}
	for _, post := range posts {
		dropped = len(b.dropped)
		it = b.classicItem(post)
		if it != nil {
			byID[post.ID] = it
		}
		if len(b.dropped) > dropped {
			leftOut[post.ID] = metaID(post, menuItemParent)
		}
	}
	for _, post := range posts {
		it = byID[post.ID]
		if it == nil {
			continue
		}
		// Children of an entry left out move up to its parent. The count
		// guards against entries that are each other's parent.
		parentID = metaID(post, menuItemParent)
		for range leftOut {
			up, ok := leftOut[parentID]
			if !ok {
				break
			}
			parentID = up
		}
		parent = byID[parentID]
		if parent == nil || parent == it {
			items = append(items, it)
			continue
		}
		parent.children = append(parent.children, it)
	}
	return items
}

// classicItem is one entry, or nil when what it links to is gone or hidden.
// An entry with no label of its own shows the title of what it links to.
func (b *menuBuilder) classicItem(post *wpsrc.Post) (it *menuItem) {
	var name, target, object, slug string
	var linked *wpsrc.Post

	name = post.Title
	object = post.MetaValue(menuItemObject)
	switch post.MetaValue(menuItemKind) {
	case postMenuItem:
		linked = b.site.Posts[metaID(post, menuItemObjectID)]
		target = b.postTarget(linked)
		if target == "" {
			b.leaveOut(name, linked, metaID(post, menuItemObjectID))
			goto end
		}
		if menuText(name) == "" {
			name = linked.Title
		}
	case termMenuItem:
		slug = b.site.TermSlugs[object][metaID(post, menuItemObjectID)]
		if slug == "" {
			b.leaveOut(name, nil, metaID(post, menuItemObjectID))
			goto end
		}
		target = "/" + termBase(b.site, object) + "/" + slug + "/"
		if menuText(name) == "" {
			name = b.site.TermNames[object][slug]
		}
	case archiveMenuItem:
		target = "/" + firstText(b.site.Rewrites().Types[object].Archive, object) + "/"
		if menuText(name) == "" {
			name = humanize(object)
		}
	default:
		target = b.rewrite(strings.TrimSpace(post.MetaValue(menuItemURL)))
	}
	it = b.item(name, target)
end:
	return it
}

// metaID is a post ID or term ID kept in postmeta, or 0.
func metaID(post *wpsrc.Post, key string) (id int) {
	var err error

	id, err = strconv.Atoi(strings.TrimSpace(post.MetaValue(key)))
	if err != nil {
		id = 0
	}
	return id
}
