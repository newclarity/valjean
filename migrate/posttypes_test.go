package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
)

// shopRules are the rewrite rules of a product type at /shop/, a nested doc
// type at /help/ and a brand taxonomy at /brands/, as WordPress writes them.
var shopRules = []string{
	"shop/?$", "index.php?post_type=product",
	"shop/([^/]+)(?:/([0-9]+))?/?$", "index.php?product=$matches[1]&page=$matches[2]",
	"help/(.+?)(?:/([0-9]+))?/?$", "index.php?doc=$matches[1]&page=$matches[2]",
	"brands/([^/]+)/?$", "index.php?product_brand=$matches[1]",
}

const shopOptions = `(1,'home','http://s.test','yes'),(2,'permalink_structure','/%postname%/','yes')`

const shopTerms = `INSERT INTO wp_terms VALUES (1,'Acme','acme',0),(2,'Top menu','top',0),(3,'post-format-aside','post-format-aside',0);
INSERT INTO wp_term_taxonomy VALUES (1,1,'product_brand','',0,1),(2,2,'nav_menu','',0,1),(3,3,'post_format','',0,1);
INSERT INTO wp_term_relationships VALUES (10,1,0),(30,2,0),(1,3,0);
INSERT INTO wp_postmeta (post_id, meta_key, meta_value) VALUES (30,'_menu_item_type','post_type_archive'),(30,'_menu_item_object','product');
`

func rulesOption(rules []string) string {
	var b strings.Builder

	for _, r := range rules {
		fmt.Fprintf(&b, `s:%d:\"%s\";`, len(r), r)
	}
	return fmt.Sprintf(`,(9,'rewrite_rules','a:%d:{%s}','yes')`, len(rules)/2, b.String())
}

func shopRow(id int, typ, name string, parent int) string {
	return fmt.Sprintf("(%d,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','See <a href=\"http://s.test/shop/\">all</a>.','%s','publish','%s',%d,'http://s.test/?p=%d','%s',0)",
		id, name, name, parent, id, typ)
}

// shopDump writes the dump of a shop and returns its folder.
func shopDump(t *testing.T, options string, more ...string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	rows := append([]string{
		shopRow(1, "post", "hello", 0),
		shopRow(10, "product", "mug", 0), shopRow(11, "product", "cup", 0),
		shopRow(20, "doc", "setup", 0), shopRow(21, "doc", "mac", 20),
		shopRow(30, "nav_menu_item", "30", 0),
		shopRow(40, "shop_order", "order-1", 0),
	}, more...)
	dump := "-- MySQL dump\nINSERT INTO wp_options (option_id, option_name, option_value, autoload) VALUES " +
		shopOptions + options + ";\n" + bizPostsSQL + strings.Join(rows, ",\n") + ";\n" + shopTerms
	if err := os.WriteFile(filepath.Join(dir, "db.sql"), []byte(dump), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func shopPlan(t *testing.T, options string, more ...string) *Plan {
	t.Helper()
	return planShop(t, shopDump(t, options, more...), "")
}

// planShop plans the shop in dir with more settings in its site file.
func planShop(t *testing.T, dir, settings string) *Plan {
	t.Helper()
	file := filepath.Join(dir, "s.yaml")
	text := "key: s\ndomains: [s.test]\nsources: {dump: db.sql}\npost_types: [post, page, product, doc]\n" + settings
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := sitespec.Load(dt.Filepath(file))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(PlanArgs{SiteDir: dt.DirPath(dir), Specs: []*sitespec.Spec{spec}, Settings: DefaultSettings()})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func coverageOf(plan *Plan, path string) (u OldURL) {
	for _, u = range plan.Coverage {
		if u.Path == path {
			return u
		}
	}
	return OldURL{}
}

func TestPostTypeAddressesFromRewriteRules(t *testing.T) {
	plan := shopPlan(t, rulesOption(shopRules))
	for id, want := range map[int][2]string{
		10: {"/shop/mug/", "content/product/mug"},
		20: {"/help/setup/", "content/doc/setup"},
		21: {"/help/setup/mac/", "content/doc/setup-mac"},
	} {
		page := pageByID(t, plan, id)
		if page.Path != want[0] || page.Bundle != want[1] {
			t.Errorf("page %d at %s in %s, want %v", id, page.Path, page.Bundle, want)
		}
	}
	if body := pageByID(t, plan, 1).Body; !strings.Contains(body, "[all](/product/)") {
		t.Errorf("link to the list page: %s", body)
	}
	for path, want := range map[string]string{
		"/shop/": "/product/", "/shop/feed/": "/product/index.xml", "/brands/acme/": "/product_brand/acme/",
	} {
		if u := coverageOf(plan, path); u.Status != URLRedirect || u.Target != want {
			t.Errorf("coverage of %s = %+v, want a redirect to %s", path, u, want)
		}
	}
	if link := plan.Menus.Menus[0].Links[0]; link.URL != "/product/" {
		t.Errorf("menu entry = %+v", link)
	}
	if got := problems(plan); strings.Contains(got, "guess") {
		t.Errorf("problems:\n%s", got)
	}
}

func TestPageKeepsListPageAddress(t *testing.T) {
	plan := shopPlan(t, rulesOption(shopRules), shopRow(50, "page", "shop", 0))
	if to, ok := plan.Redirects.Exact["/shop/"]; ok {
		t.Errorf("/shop/ redirects to %s though a page is there", to)
	}
	if link := plan.Menus.Menus[0].Links[0]; link.PageRef != "/pages/shop" {
		t.Errorf("menu entry = %+v", link)
	}
}

func TestListPageAtTypeName(t *testing.T) {
	plan := shopPlan(t, rulesOption([]string{"product/?$", "index.php?post_type=product",
		"product/([^/]+)(?:/([0-9]+))?/?$", "index.php?product=$matches[1]&page=$matches[2]"}))
	if u := coverageOf(plan, "/product/"); u.Status != URLPage {
		t.Errorf("coverage of /product/ = %+v", u)
	}
}

func TestPostTypeWithoutRulesWarns(t *testing.T) {
	plan := shopPlan(t, "")
	if got := pageByID(t, plan, 21).Path; got != "/doc/setup/mac/" {
		t.Errorf("nested doc at %s", got)
	}
	got := problems(plan)
	for _, want := range []string{"post type doc,", "post type product,", "taxonomy product_brand,"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("want one warning about %q:\n%s", want, got)
		}
	}
}

func TestStarterListsPostTypes(t *testing.T) {
	starter := func(options string) string {
		dir := shopDump(t, options)
		files, err := Starters(StarterArgs{Sources: []dt.Filepath{dt.Filepath(filepath.Join(dir, "db.sql"))}, OutDir: dt.DirPath(dir)})
		if err != nil {
			t.Fatal(err)
		}
		return files[0].Text
	}
	want := "post_types:\n  - post\n  - page\n  # - doc  # items: 2\n  # - product  # items: 2\n\n"
	if got := starter(rulesOption(shopRules)); !strings.Contains(got, want) {
		t.Errorf("site file lacks\n%s\n%s", want, got)
	}
	// Without rules nothing tells which types visitors could see.
	if got := starter(""); !strings.Contains(got, "# - shop_order  # items: 1") {
		t.Errorf("site file:\n%s", got)
	}
}

func TestPostFormat(t *testing.T) {
	for settings, want := range map[string][2]any{
		"": {"aside", nil},
		"taxonomies: {post_format: {skip: true}}\n":                                       {nil, nil},
		"taxonomies: {post_format: {hugo: formats, terms: {post-format-aside: aside}}}\n": {nil, []string{"aside"}},
	} {
		plan := planShop(t, shopDump(t, rulesOption(shopRules)), settings)
		fm := pageByID(t, plan, 1).frontMatter
		if got := fm.Get("post_format"); got != want[0] {
			t.Errorf("%q: post_format = %v, want %v", settings, got, want[0])
		}
		if got := fm.Get("formats"); fmt.Sprint(got) != fmt.Sprint(want[1]) {
			t.Errorf("%q: formats = %v, want %v", settings, got, want[1])
		}
		// A post with the standard format gets no field.
		if got := pageByID(t, plan, 10).frontMatter.Get("post_format"); got != nil {
			t.Errorf("%q: standard post_format = %v", settings, got)
		}
	}
}
