package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
)

// bizOptions is a business site's front page and posts page settings.
const bizOptions = `(3,'show_on_front','page','yes'),(4,'page_on_front','1','yes'),(5,'page_for_posts','2','yes'),(6,'stylesheet','biz','yes'),(7,'blogname','Biz &amp; Co','yes')`

// bizPostsSQL starts every INSERT of posts; the dump reader takes a table's
// columns to be the same throughout, as mysqldump writes them.
const bizPostsSQL = `INSERT INTO wp_posts (ID, post_author, post_date, post_date_gmt, post_content, post_title, post_status, post_name, post_parent, guid, post_type, menu_order) VALUES
`

// bizRow is one published wp_posts row of a test dump.
func bizRow(id, typ, name, title, content string) string {
	content = strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", `\n`).Replace(content)
	return "(" + id + ",1,'2020-01-01 00:00:00','2020-01-01 00:00:00','" + content + "','" + title +
		"','publish','" + name + "',0,'http://b.test/?p=" + id + "','" + typ + "',0)"
}

const (
	bizNav = `<!-- wp:navigation-submenu {"label":"About","type":"page","id":3,"url":"http://b.test/old-about/","kind":"post-type"} -->
<!-- wp:navigation-link {"label":"Fish \u0026amp; Chips","type":"page","id":4,"url":"http://b.test/contact/","kind":"post-type"} /-->
<!-- /wp:navigation-submenu -->
<!-- wp:navigation-link {"label":"Gone","type":"page","id":99,"kind":"post-type"} /-->
<!-- wp:navigation-link {"label":"Shop","url":"https://shop.test/"} /-->
<!-- wp:home-link {"label":"Start"} /-->`
	bizFront = `<!-- wp:template-part {"slug":"header"} /-->
<!-- wp:template-part {"slug":"hero"} /-->
<!-- wp:post-content /-->
<!-- wp:query {"queryId":0} --><div><!-- wp:post-title /--><!-- wp:query-no-results --><p>Nothing found</p><!-- /wp:query-no-results --></div><!-- /wp:query -->
<!-- wp:template-part {"slug":"footer"} /-->`
	bizForm = `<!-- wp:paragraph --><p>Write to us.</p><!-- /wp:paragraph -->
<!-- wp:jetpack/contact-form {"to":"x@b.test"} --><div><!-- wp:jetpack/field-name {"required":true} /--></div><!-- /wp:jetpack/contact-form -->
<!-- wp:latest-posts /-->`
)

func bizPosts() []string {
	return []string{
		bizRow("1", "page", "home", "Home", "<!-- wp:paragraph --><p>Page text.</p><!-- /wp:paragraph -->"),
		bizRow("2", "page", "news", "News", ""),
		bizRow("3", "page", "about", "About", "About us"),
		bizRow("4", "page", "contact", "Contact", bizForm),
		bizRow("5", "post", "hello", "Hello", `See <a href="http://b.test/home/">home</a>.`),
	}
}

func bizTheme() []string {
	return []string{
		bizRow("10", "wp_template", "front-page", "Front Page", bizFront),
		bizRow("11", "wp_template_part", "header", "Header", `<!-- wp:site-title /--><!-- wp:navigation {"ref":20} /-->`),
		bizRow("12", "wp_template_part", "hero", "Hero", `<h1>Big promise</h1><a class="button">Learn more</a>`),
		bizRow("13", "wp_template_part", "footer", "Footer", `<p>1 Main Street</p><!-- wp:navigation --><!-- wp:navigation-link {"label":"Contact","url":"/contact/"} /--><!-- /wp:navigation -->`),
		bizRow("14", "wp_template", "front-page", "Other theme", "<p>Wrong theme</p>"),
		bizRow("20", "wp_navigation", "navigation", "Navigation", bizNav),
		bizRow("21", "wp_navigation", "old", "Old", bizNav),
	}
}

// menusOfTestSite is the menus: part of the site file buildBizPlan makes.
var menusOfTestSite map[string]sitespec.Targets

func buildBizPlan(t *testing.T, config, options string, posts []string, extra ...string) (*Plan, string) {
	t.Helper()
	dir := t.TempDir()
	dump := `-- MySQL dump
INSERT INTO wp_options (option_id, option_name, option_value, autoload) VALUES
(1,'home','http://b.test','yes'),(2,'permalink_structure','/%postname%/','yes')` + options + ";\n" + bizPostsSQL + strings.Join(posts, ",\n") + `;
INSERT INTO wp_terms VALUES (1,'biz','biz',0),(2,'other','other',0),(3,'Empty','empty',0),(4,'Used','used',0);
INSERT INTO wp_term_taxonomy VALUES (1,1,'wp_theme','',0,1),(2,2,'wp_theme','',0,1),(3,3,'category','',0,0),(4,4,'category','',0,1);
INSERT INTO wp_term_relationships VALUES (10,1,0),(11,1,0),(12,1,0),(13,1,0),(14,2,0),(5,4,0);
` + strings.Join(extra, "\n")
	for name, text := range map[string]string{
		"db.sql":    dump,
		"b.yaml":    "key: b\ndomains: [b.test, b.example]\nsources: {dump: db.sql}\n",
		"hugo.toml": config,
	} {
		err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}
	spec, err := sitespec.Load(dt.Filepath(filepath.Join(dir, "b.yaml")))
	if err != nil {
		t.Fatal(err)
	}
	spec.Menus = menusOfTestSite
	plan, err := BuildPlan(PlanArgs{SiteDir: dt.DirPath(dir), Specs: []*sitespec.Spec{spec}, Settings: DefaultSettings()})
	if err != nil {
		t.Fatal(err)
	}
	return plan, dir
}

func pageByID(t *testing.T, plan *Plan, id int) *Page {
	t.Helper()
	for _, pg := range plan.Pages {
		if pg.ID == id {
			return pg
		}
	}
	t.Fatalf("no page %d", id)
	return nil
}

func problems(plan *Plan) string {
	var lines []string
	for _, p := range plan.Problems {
		lines = append(lines, p.String())
	}
	return strings.Join(lines, "\n")
}

func TestFrontPageAndPostsPage(t *testing.T) {
	plan, dir := buildBizPlan(t, "", ","+bizOptions, bizPosts())
	home, news := pageByID(t, plan, 1), pageByID(t, plan, 2)
	if home.Path != "/" || home.Bundle != "content" || home.IndexFile() != "_index.md" || home.Body != "Page text." {
		t.Errorf("home page = %+v", home)
	}
	text, err := home.Markdown()
	if err != nil || strings.Contains(text, "\nurl:") || !strings.Contains(text, "- /home/") {
		t.Errorf("home page front matter (err %v):\n%s", err, text)
	}
	if news.Path != "/news/" || news.Bundle != "content/posts" || news.IndexFile() != "_index.md" {
		t.Errorf("posts page = %+v", news)
	}
	if body := pageByID(t, plan, 5).Body; !strings.Contains(body, "[home](/)") {
		t.Errorf("a link to the front page's own path became %q", body)
	}
	if got := plan.Redirects.IDs["b"]["1"]; got != "/" {
		t.Errorf("/?p=1 goes to %q", got)
	}
	for _, l := range plan.Shortlinks {
		if l.ID == 1 {
			t.Errorf("a server rule sends the home page to itself: %+v", l)
		}
	}
	// A home page the user already has is not written over.
	err = os.MkdirAll(filepath.Join(dir, "content"), 0o755)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "content/_index.md"), []byte("mine"), 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	count, _, err := plan.ExistingContent()
	if err != nil || count != 1 {
		t.Errorf("ExistingContent = %d, %v; want 1", count, err)
	}
}

func TestLatestPostsOnFrontIgnoresOldPageSettings(t *testing.T) {
	plan, _ := buildBizPlan(t, "", ","+strings.Replace(bizOptions, "'show_on_front','page'", "'show_on_front','posts'", 1), bizPosts())
	if got := pageByID(t, plan, 1); got.Path != "/home/" || got.Bundle != "content/pages/home" {
		t.Errorf("page = %+v", got)
	}
}

func TestEmptyFrontPageWarns(t *testing.T) {
	posts := bizPosts()
	posts[0] = bizRow("1", "page", "home", "Home", "")
	plan, _ := buildBizPlan(t, "", ","+bizOptions, posts)
	if !strings.Contains(problems(plan), "the front page is empty") {
		t.Errorf("no warning:\n%s", problems(plan))
	}
}

func TestFormAndDroppedBlocksAreReported(t *testing.T) {
	plan, _ := buildBizPlan(t, "", ","+bizOptions, bizPosts())
	if n := strings.Count(problems(plan), "/contact/: the page had a form (block jetpack/contact-form)"); n != 1 {
		t.Errorf("%d form warnings, want 1:\n%s", n, problems(plan))
	}
	names, pages := plan.DroppedBlockSummary()
	if len(names) != 1 || pages["latest-posts"] != 1 {
		t.Errorf("dropped blocks = %v %v", names, pages)
	}
	for _, kept := range []string{
		`<!-- wp:kadence/form --><form action="/x">f</form><!-- /wp:kadence/form -->`,
		`<!-- wp:contact-form-7/contact-form-selector {"id":1} --><div>[contact-form-7 id="1"]</div><!-- /wp:contact-form-7/contact-form-selector -->`,
		`<!-- wp:acme/performance --><p>x</p><!-- /wp:acme/performance -->`,
	} {
		posts := bizPosts()
		posts[3] = bizRow("4", "page", "contact", "Contact", kept)
		plan, _ = buildBizPlan(t, "", ","+bizOptions, posts)
		if strings.Contains(problems(plan), "had a form") {
			t.Errorf("warned of a form that stays in the page: %s", kept)
		}
	}
}

func TestBlockThemeFrontPageAndMenus(t *testing.T) {
	plan, dir := buildBizPlan(t, "title = \"B\"", ","+bizOptions, append(bizPosts(), bizTheme()...))
	home := pageByID(t, plan, 1)
	if want := "# Big promise\n\nLearn more\n\nPage text."; home.Body != want {
		t.Errorf("home page = %q, want %q", home.Body, want)
	}
	if !strings.Contains(problems(plan), `footer isn't converted; put what you need in your Hugo theme's: "1 Main Street"`) {
		t.Errorf("the footer's text isn't reported:\n%s", problems(plan))
	}
	want := `# Added by valjean: WordPress menus.
[[menus.main]]
  name = "About"
  pageRef = "/pages/about"
  identifier = "about"
  weight = 1
[[menus.main]]
  name = "Fish & Chips"
  pageRef = "/pages/contact"
  parent = "about"
  weight = 2
[[menus.main]]
  name = "Shop"
  url = "https://shop.test/"
  weight = 3
[[menus.main]]
  name = "Start"
  pageRef = "/"
  weight = 4
[[menus.footer]]
  name = "Contact"
  pageRef = "/pages/contact"
  weight = 1
`
	if got := plan.Menus.Block(); got != want {
		t.Errorf("menus:\n%s\nwant:\n%s", got, want)
	}
	types := plan.Sites[0].IgnoredTypes
	if types["wp_navigation"] != 1 || types["wp_template"] != 1 || types["wp_template_part"] != 2 {
		t.Errorf("ignored types = %v", types)
	}
	if plan.Menus.Action != PermalinksAppend {
		t.Fatalf("action = %s (%s)", plan.Menus.Action, plan.Menus.Reason)
	}
	result, err := plan.Write(WriteArgs{Context: t.Context()})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "hugo.toml"))
	if err != nil || !result.MenusAdded || !strings.HasSuffix(string(data), "\n"+want) {
		t.Errorf("hugo.toml (err %v):\n%s", err, data)
	}
}

func TestFrontPageTemplateWithoutAPage(t *testing.T) {
	posts := append(bizPosts(), bizTheme()...)
	plan, _ := buildBizPlan(t, "", ",(6,'stylesheet','biz','yes'),(7,'blogname','Biz &amp; Co','yes')", posts)
	home := pageByID(t, plan, 10)
	text, err := home.Markdown()
	if err != nil || home.Path != "/" || !strings.Contains(text, "title: Biz & Co\n") || !strings.Contains(home.Body, "# Big promise") {
		t.Errorf("home page (err %v):\n%s", err, text)
	}
}

func TestMenusLeaveOtherConfigsAlone(t *testing.T) {
	posts := append(bizPosts(), bizTheme()...)
	for _, config := range []string{
		"[menu]\n  [[menu.main]]\n    name = \"x\"\n", "[[menus.main]]\nname = \"x\"\n", menusMarker + "\n[[menus.main]]\n",
	} {
		plan, _ := buildBizPlan(t, config, ","+bizOptions, posts)
		if plan.Menus.Action != PermalinksManual || plan.Menus.Reason == "" {
			t.Errorf("%q: action %s, reason %q", config, plan.Menus.Action, plan.Menus.Reason)
		}
	}
	plan, _ := buildBizPlan(t, "", ","+bizOptions, posts)
	plan, _ = buildBizPlan(t, "title = \"B\"\n\n"+plan.Menus.Block(), ","+bizOptions, posts)
	if plan.Menus.Action != PermalinksPresent {
		t.Errorf("menus already there: action %s, reason %q", plan.Menus.Action, plan.Menus.Reason)
	}
}

func TestNewestMenuAndPageList(t *testing.T) {
	// Nothing edited in the header: WordPress shows the newest menu.
	posts := append(bizPosts(), bizRow("20", "wp_navigation", "navigation", "Navigation", "<!-- wp:page-list /-->"))
	plan, _ := buildBizPlan(t, "", ","+bizOptions, posts)
	if len(plan.Menus.Menus) != 1 || plan.Menus.Menus[0].Name != "main" {
		t.Fatalf("menus = %+v", plan.Menus.Menus)
	}
	var got []string
	for _, l := range plan.Menus.Menus[0].Links {
		got = append(got, l.Name+" "+l.PageRef)
	}
	if want := "About /pages/about, Contact /pages/contact, Home /, News /posts"; strings.Join(got, ", ") != want {
		t.Errorf("page list = %s, want %s", strings.Join(got, ", "), want)
	}
	// A classic theme's site may have one left over.
	plan, _ = buildBizPlan(t, "", ","+bizOptions, append(posts, bizRow("30", "nav_menu_item", "30", "", "")))
	if len(plan.Menus.Menus) != 0 {
		t.Errorf("a classic theme got menus %+v", plan.Menus.Menus)
	}
}

func TestEmptyCategoryRedirect(t *testing.T) {
	plan, _ := buildBizPlan(t, "", ","+bizOptions, bizPosts())
	for from, want := range map[string]string{
		"/category/used/": "/categories/used/", "/category/empty/": "/categories/", "/category/empty/feed/": siteFeed,
	} {
		if got := plan.Redirects.Exact[from]; got != want {
			t.Errorf("%s goes to %q, want %q", from, got, want)
		}
	}
}

func TestParseBlocks(t *testing.T) {
	src := `<!-- /wp:stray --><!-- wp:core/group {"a":{"b":1}} -->x<!-- wp:open --><!-- wp:image /--><!-- /wp:group --><!-- wp:unclosed -->`
	blocks := parseBlocks(src)
	if len(blocks) != 1 || blocks[0].name != "group" || len(blocks[0].children) != 1 || blocks[0].children[0].name != "image" {
		t.Fatalf("blocks = %+v", blocks)
	}
	if got := replaceBlocks(src, func(b *block) (string, bool) { return "I", b.name == "image" }); !strings.Contains(got, "<!-- wp:open -->I<!-- /wp:group -->") {
		t.Errorf("replaceBlocks = %s", got)
	}
}
