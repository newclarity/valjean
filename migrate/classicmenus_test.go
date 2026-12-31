package migrate

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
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
	if !strings.Contains(problems(plan), "deleted or skipped, by menu: site-menu: Gone") {
		t.Errorf("no warning of the entry whose page is gone:\n%s", problems(plan))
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
		"http://b.example/", "http://b.example/blog/", "http://www.b.example/blog", "http://b.example/blog/about/#us", "http://b.example/blogger/",
		"/legal/", "/blog/contact/", "http://b.example/blog/?p=3&amp;x=1#top", "/blog/?page_id=4", "http://b.example/blog/?p=999",
		"http://b.example/blog/wp-content/uploads/a.png", "#x", "https://other.test/a/",
	}
	want := []string{
		"http://b.example/", "/", "/", "/about/#us", "http://b.example/blogger/",
		"http://b.example/legal/", "/contact/", "/about/#top", "/contact/", "/?p=999",
		"/blog/wp-content/uploads/a.png", "#x", "https://other.test/a/",
	}
	content := ""
	for _, l := range links {
		content += `<a href="` + l + `">x</a> `
	}
	posts := append(bizPosts(), bizRow("6", "post", "links", "Links", content))
	extra := `INSERT INTO wp_terms VALUES (50,'M','m',0);
INSERT INTO wp_term_taxonomy VALUES (50,50,'nav_menu','',0,1);
` + classicItemSQL(101, 1, 50, "Company", "custom", "custom", "101", "0", "http://b.example/") +
		classicItemSQL(102, 2, 50, "Blog", "custom", "custom", "102", "0", "http://b.example/blog/") +
		classicItemSQL(103, 3, 50, "About", "post_type", "page", "3", "0", "") +
		classicItemSQL(104, 4, 50, "Used", "taxonomy", "category", "4", "0", "") +
		classicItemSQL(105, 5, 50, "Short", "custom", "custom", "105", "0", "/blog/?p=4")
	plan, _ := buildBizPlan(t, "", ",(30,'home','http://b.example/blog','yes')", posts, extra)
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
	if want := "Company http://b.example/, Blog /, About /pages/about, Used /categories/used/, Short /pages/contact"; strings.Join(got, ", ") != want {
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

func TestLinksOfADevelopmentCopyInASubfolder(t *testing.T) {
	for _, home := range []string{"http://localhost:8080/biz", "http://b.test/biz"} {
		host := strings.TrimSuffix(home, "/biz")
		posts := append(bizPosts(), bizRow("6", "post", "links", "Links",
			`<a href="/about/">a</a> <a href="/gone/">a</a> <a href="/biz/contact/">a</a> <a href="`+host+`/contact/">a</a> <a href="`+home+`/about/">a</a>`))
		extra := `INSERT INTO wp_terms VALUES (50,'M','m',0);
INSERT INTO wp_term_taxonomy VALUES (50,50,'nav_menu','',0,1);
` + classicItemSQL(101, 1, 50, "About", "custom", "custom", "101", "0", "/about") +
			classicItemSQL(102, 2, 50, "Gone", "custom", "custom", "102", "0", "/gone")
		plan, _ := buildBizPlan(t, "", ",(30,'home','"+home+"','yes')", posts, extra)
		want := "[a](/about/) [a](/gone/) [a](/contact/) [a](/contact/) [a](/about/)"
		if strings.Contains(home, "localhost") {
			// The site file does not name localhost, so its URLs are left alone.
			want = "[a](/about/) [a](/gone/) [a](/contact/) [a](" + host + "/contact/) [a](" + home + "/about/)"
		}
		if got := pageByID(t, plan, 6).Body; got != want {
			t.Errorf("%s: body = %s\nwant %s", home, got, want)
		}
		links := plan.Menus.Menus[0].Links
		if len(links) != 2 || links[0].PageRef != "/pages/about" || links[1].URL != "/gone" {
			t.Errorf("%s: menu = %+v", home, links)
		}
	}
}

func TestChildrenOfAnEntryLeftOutMoveUp(t *testing.T) {
	extra := `INSERT INTO wp_terms VALUES (50,'M','m',0);
INSERT INTO wp_term_taxonomy VALUES (50,50,'nav_menu','',0,1);
` + classicItemSQL(101, 1, 50, "Top", "post_type", "page", "3", "0", "") +
		classicItemSQL(102, 2, 50, "Mid", "taxonomy", "category", "3", "101", "") +
		classicItemSQL(103, 3, 50, "Mid2", "taxonomy", "category", "3", "102", "") +
		classicItemSQL(104, 4, 50, "Leaf", "post_type", "page", "4", "103", "")
	plan, _ := buildBizPlan(t, "", ","+bizOptions, bizPosts(), extra)
	links := plan.Menus.Menus[0].Links
	if len(links) != 2 || links[1].Name != "Leaf" || links[1].Parent == "" || links[1].Parent != links[0].Identifier {
		t.Errorf("menu = %+v", links)
	}
}

func TestIsDevHost(t *testing.T) {
	for home, want := range map[string]bool{
		"http://localhost/a": true, "http://127.0.0.1/a": true, "https://b.example:8443/a": true, "https://b.local/a": true,
		"http://b.dev/a": true, "https://b.dev/a": false, "http://b.box/a": true, "https://b.box/a": false,
		"http://b.example/a": false, "http://dev.example/a": false,
	} {
		u, err := url.Parse(home)
		if err != nil {
			t.Fatal(err)
		}
		if isDevHost(u) != want {
			t.Errorf("isDevHost(%s) = %v", home, !want)
		}
	}
}

func TestMenuNamesFromTheSiteFile(t *testing.T) {
	for _, tc := range []struct {
		menus     map[string]sitespec.Targets
		locations string
		want      string
		problem   string
	}{
		{nil, bizLocations, "main extra footer", ""},
		{map[string]sitespec.Targets{"extra": {"main"}}, bizLocations, "site-menu main footer", ""},
		{map[string]sitespec.Targets{"extra": {}, "legal": {"fine-print"}}, bizLocations, "main fine-print", ""},
		{map[string]sitespec.Targets{"gone": {"x"}}, bizLocations, "main extra footer", "doesn't have: gone; it has: site-menu, extra, legal"},
		{nil, "", "extra legal site-menu", "no menu is named main"},
		{map[string]sitespec.Targets{"extra": {"extra"}}, "", "extra legal site-menu", "no menu is named main"},
		{map[string]sitespec.Targets{"extra": {"sidebar"}}, "", "sidebar legal site-menu", ""},
	} {
		menusOfTestSite = tc.menus
		options := bizOptions
		if tc.locations != "" {
			options += themeMods(tc.locations)
		}
		plan, _ := buildBizPlan(t, "", ","+options, bizPosts(), classicMenusSQL)
		menusOfTestSite = nil
		if got := menuNames(plan); got != tc.want {
			t.Errorf("%v: menus = %s, want %s", tc.menus, got, tc.want)
		}
		got := problems(plan)
		if tc.problem != "" && !strings.Contains(got, tc.problem) || tc.problem == "" && (strings.Contains(got, "named main") || strings.Contains(got, "doesn't have:")) {
			t.Errorf("%v: problems, want %q:\n%s", tc.menus, tc.problem, got)
		}
	}
}

func TestStarterListsMenus(t *testing.T) {
	for _, tc := range []struct{ locations, want string }{
		{bizLocations, "\nmenus:\n  site-menu: main  # entries: 9; shown in: mobile, primary\n  extra: extra  # entries: 1\n  legal: footer  # entries: 1; shown in: footer"},
		{"", "change its right side to main."},
	} {
		options := bizOptions
		if tc.locations != "" {
			options += themeMods(tc.locations)
		}
		_, dir := buildBizPlan(t, "", ","+options, bizPosts(), classicMenusSQL)
		files, err := Starters(StarterArgs{Sources: []dt.Filepath{dt.Filepath(filepath.Join(dir, "db.sql"))}, OutDir: dt.DirPath(dir)})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(files[0].Text, tc.want) {
			t.Errorf("no %q in:\n%s", tc.want, files[0].Text)
		}
		_, err = sitespec.Parse([]byte(files[0].Text), dt.Filepath(filepath.Join(dir, "x.yaml")))
		if err != nil {
			t.Error(err)
		}
	}
}
