package migrate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/newclarity/valjean/wpsrc"
)

// classicItemSQL is one menu entry: the post, its menu and its settings.
func classicItemSQL(id, order, menu int, title, kind, object, objectID, parent, url string) string {
	sql := bizPostsSQL + fmt.Sprintf(`(%d,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','','%s','publish','%d',0,'','nav_menu_item',%d);
INSERT INTO wp_term_relationships VALUES (%d,%d,0);
`, id, title, id, order, id, menu)
	for key, value := range map[string]string{
		menuItemKind: kind, menuItemObject: object, menuItemObjectID: objectID, menuItemParent: parent, menuItemURL: url,
	} {
		sql += fmt.Sprintf("INSERT INTO wp_postmeta (post_id, meta_key, meta_value) VALUES (%d,'%s','%s');\n", id, key, value)
	}
	return sql
}

// classicMenusSQL has a main menu (term 50), a footer menu (51) and a third
// menu no place shows (52).
var classicMenusSQL = `INSERT INTO wp_terms VALUES (50,'Site menu','site-menu',0),(51,'Legal','legal',0),(52,'Extra','extra',0);
INSERT INTO wp_term_taxonomy VALUES (50,50,'nav_menu','',0,1),(51,51,'nav_menu','',0,1),(52,52,'nav_menu','',0,1);
` + strings.Join([]string{
	// Listed out of order, with a child before its parent.
	classicItemSQL(101, 2, 50, "Write to us", "post_type", "page", "4", "102", ""),
	classicItemSQL(102, 1, 50, "", "post_type", "page", "3", "0", ""),
	classicItemSQL(103, 3, 50, "", "taxonomy", "category", "4", "102", ""),
	classicItemSQL(104, 4, 50, "Empty", "taxonomy", "category", "3", "0", ""),
	classicItemSQL(105, 5, 50, "Gone", "post_type", "page", "999", "0", ""),
	classicItemSQL(106, 6, 50, "Orphan", "custom", "custom", "106", "105", "https://shop.test/"),
	classicItemSQL(107, 7, 50, "Home", "custom", "custom", "107", "0", "http://b.test"),
	classicItemSQL(108, 8, 50, "Services", "custom", "custom", "108", "0", "#"),
	classicItemSQL(109, 9, 50, "Gone topic", "taxonomy", "category", "77", "0", ""),
	classicItemSQL(120, 1, 51, "Contact", "post_type", "page", "4", "0", ""),
	classicItemSQL(130, 1, 52, "News", "post_type", "page", "2", "0", ""),
}, "")

func themeMods(locations string) string {
	return `,(20,'theme_mods_biz','a:2:{i:0;b:0;s:18:\"nav_menu_locations\";a:3:{` + locations + `}}','yes')`
}

const bizLocations = `s:6:\"footer\";i:51;s:7:\"primary\";s:2:\"50\";s:6:\"mobile\";i:50;`

func menuNames(plan *Plan) string {
	var names []string
	for _, m := range plan.Menus.Menus {
		names = append(names, m.Name)
	}
	return strings.Join(names, " ")
}

func TestClassicMenus(t *testing.T) {
	plan, _ := buildBizPlan(t, "", ","+bizOptions+themeMods(bizLocations), bizPosts(), classicMenusSQL)
	if got := menuNames(plan); got != "main extra footer" {
		t.Fatalf("menus = %s", got)
	}
	want := []MenuLink{
		{Name: "About", PageRef: "/pages/about", Identifier: "about", Weight: 1},
		{Name: "Write to us", PageRef: "/pages/contact", Parent: "about", Weight: 2},
		{Name: "Used", URL: "/categories/used/", Parent: "about", Weight: 3},
		{Name: "Orphan", URL: "https://shop.test/", Weight: 4},
		{Name: "Home", PageRef: "/", Weight: 5},
		{Name: "Services", URL: "#", Weight: 6},
	}
	got := plan.Menus.Menus[0].Links
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i] != want[i] {
			t.Fatalf("main menu =\n%+v\nwant\n%+v", got, want)
		}
	}
	if !strings.Contains(problems(plan), "term they list: Empty") {
		t.Errorf("no warning of the entry left out:\n%s", problems(plan))
	}
	if n := plan.Sites[0].IgnoredTypes[menuItemType]; n != 0 {
		t.Errorf("%d converted menu entries are reported as ignored", n)
	}
}

func TestClassicMenusWithoutPlaces(t *testing.T) {
	plan, _ := buildBizPlan(t, "", ","+bizOptions, bizPosts(), classicMenusSQL)
	if got := menuNames(plan); got != "extra legal site-menu" {
		t.Errorf("menus = %s", got)
	}
}

func TestMenuPlaces(t *testing.T) {
	some := []*wpsrc.Post{{}}
	menus := map[string][]*wpsrc.Post{"a": some, "b": some, "c": some, "big": {{}, {}}}
	for _, tc := range []struct {
		locations  map[string]string
		main, foot string
	}{
		{map[string]string{"top": "b", "primary": "a", "footer-menu": "c"}, "a", "c"},
		{map[string]string{"top": "b", "social": "c"}, "b", ""},
		{map[string]string{"sidebar-nav": "b", "social-footer": "c"}, "b", "c"},
		{map[string]string{"primary": "empty", "footer": "b"}, "", "b"},
		{map[string]string{"primary": "a", "footer": "a"}, "a", ""},
		{map[string]string{"primary": "a", "primary_menu": "big"}, "big", ""},
		{map[string]string{"primary": "a", "top": "big"}, "a", ""},
		{map[string]string{"left": "a", "right": "b"}, "", ""},
	} {
		gotMain, gotFoot := menuPlaces(tc.locations, menus)
		if gotMain != tc.main || gotFoot != tc.foot {
			t.Errorf("menuPlaces(%v) = %q, %q; want %q, %q", tc.locations, gotMain, gotFoot, tc.main, tc.foot)
		}
	}
}

func TestThemeSettingsIgnoreCase(t *testing.T) {
	options := strings.Replace(bizOptions, "'stylesheet','biz'", "'stylesheet','BIZ'", 1)
	plan, _ := buildBizPlan(t, "", ","+options+themeMods(bizLocations), bizPosts(), classicMenusSQL)
	if got := menuNames(plan); got != "main extra footer" {
		t.Errorf("menus = %s", got)
	}
}

func TestLinksOfASiteInASubfolder(t *testing.T) {
	links := []string{
		"http://b.test/", "http://b.test/blog/", "http://www.b.test/blog", "http://b.test/blog/about/#us", "http://b.test/blogger/",
		"/legal/", "/blog/contact/", "http://b.test/blog/?p=3&amp;x=1#top", "/blog/?page_id=4", "http://b.test/blog/?p=999",
		"http://b.test/blog/wp-content/uploads/a.png", "#x", "https://other.test/a/",
	}
	want := []string{
		"http://b.test/", "/", "/", "/about/#us", "http://b.test/blogger/",
		"http://b.test/legal/", "/contact/", "/about/#top", "/contact/", "/?p=999",
		"/blog/wp-content/uploads/a.png", "#x", "https://other.test/a/",
	}
	content := ""
	for _, l := range links {
		content += `<a href="` + l + `">x</a> `
	}
	posts := append(bizPosts(), bizRow("6", "post", "links", "Links", content))
	extra := `INSERT INTO wp_terms VALUES (50,'M','m',0);
INSERT INTO wp_term_taxonomy VALUES (50,50,'nav_menu','',0,1);
` + classicItemSQL(101, 1, 50, "Company", "custom", "custom", "101", "0", "http://b.test/") +
		classicItemSQL(102, 2, 50, "Blog", "custom", "custom", "102", "0", "http://b.test/blog/") +
		classicItemSQL(103, 3, 50, "About", "post_type", "page", "3", "0", "") +
		classicItemSQL(104, 4, 50, "Used", "taxonomy", "category", "4", "0", "") +
		classicItemSQL(105, 5, 50, "Short", "custom", "custom", "105", "0", "/blog/?p=4")
	plan, _ := buildBizPlan(t, "", ",(30,'home','http://b.test/blog','yes')", posts, extra)
	body := pageByID(t, plan, 6).Body
	for i, w := range want {
		if !strings.Contains(body, "[x]("+w+")") {
			t.Errorf("%s should become %s:\n%s", links[i], w, body)
		}
	}
	var got []string
	for _, l := range plan.Menus.Menus[0].Links {
		got = append(got, l.Name+" "+l.PageRef+l.URL)
	}
	if want := "Company http://b.test/, Blog /, About /pages/about, Used /categories/used/, Short /pages/contact"; strings.Join(got, ", ") != want {
		t.Errorf("menu = %s\nwant   %s", strings.Join(got, ", "), want)
	}
}

func TestShortlinkInContent(t *testing.T) {
	posts := append(bizPosts(), bizRow("6", "post", "links", "Links", `<a href="http://b.test/?p=3">a</a> <a href="/?page_id=1">h</a>`))
	plan, _ := buildBizPlan(t, "", ","+bizOptions, posts)
	if got := pageByID(t, plan, 6).Body; got != "[a](/about/) [h](/)" {
		t.Errorf("body = %s", got)
	}
}
