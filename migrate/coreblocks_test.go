package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
)

// corePost is one row of a test dump's wp_posts.
type corePost struct {
	id                                   int
	typ, name, title, content, excerpt   string
	parent, order                        int
	status, file, alt, meta, dateAndTime string
}

func sqlText(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", `\n`).Replace(s) + "'"
}

func uploaded(id int, file, title, caption, meta string) corePost {
	return corePost{id: id, typ: "attachment", status: "inherit", name: "f" + strconv.Itoa(id), title: title, excerpt: caption, parent: 1, file: file, meta: meta}
}

const (
	photoMeta = `a:3:{s:5:"width";i:800;s:6:"height";i:600;s:5:"sizes";a:1:{s:9:"thumbnail";a:3:{s:4:"file";s:13:"a-150x150.jpg";s:5:"width";i:150;s:6:"height";i:150;}}}`
	songMeta  = `a:1:{s:6:"artist";s:5:"Ada L";}`
)

// coreUploads are attached to post 1, in an order the uploads' IDs don't give.
func coreUploads() []corePost {
	return []corePost{
		uploaded(10, "2020/01/a.jpg", "A", "A <em>red</em>\nbarn", photoMeta),
		uploaded(11, "2020/01/b.png", "B", "", ""),
		uploaded(12, "2020/01/one.mp3", "One & only", "", songMeta),
		uploaded(13, "2020/01/two.ogg", "Two", "Second song", ""),
		uploaded(14, "2020/01/film.mp4", "Film", "", ""),
	}
}

func buildCorePlan(t *testing.T, options string, posts []corePost, extra ...string) *Plan {
	t.Helper()
	var rows, meta []string
	dir := t.TempDir()
	for _, p := range posts {
		if p.status == "" {
			p.status = "publish"
		}
		if p.dateAndTime == "" {
			p.dateAndTime = "2020-01-01 00:00:00"
		}
		date := sqlText(p.dateAndTime)
		id := strconv.Itoa(p.id)
		rows = append(rows, "("+id+",1,"+date+","+date+","+sqlText(p.content)+","+sqlText(p.title)+","+sqlText(p.excerpt)+","+sqlText(p.status)+
			",'open','open','',"+sqlText(p.name)+",'','',"+date+","+date+",'',"+strconv.Itoa(p.parent)+",'http://b.test/?p="+id+"',"+strconv.Itoa(p.order)+","+sqlText(p.typ)+",'',0)")
		for key, value := range map[string]string{"_wp_attached_file": p.file, "_wp_attachment_metadata": p.meta, "_wp_attachment_image_alt": p.alt} {
			if value != "" {
				meta = append(meta, "("+strconv.Itoa(len(meta)+1)+","+id+","+sqlText(key)+","+sqlText(value)+")")
			}
		}
	}
	dump := "-- MySQL dump\nINSERT INTO wp_options VALUES (1,'home','http://b.test','yes'),(2,'permalink_structure','/%postname%/','yes')" + options + ";\n" +
		"INSERT INTO wp_posts VALUES " + strings.Join(rows, ",\n") + ";\n"
	if len(meta) > 0 {
		dump += "INSERT INTO wp_postmeta VALUES " + strings.Join(meta, ",\n") + ";\n"
	}
	dump += "INSERT INTO wp_terms VALUES (7,'News','news',0),(8,'Dropped','dropped',0);\n" +
		"INSERT INTO wp_term_taxonomy VALUES (7,7,'category','',0,1),(8,8,'category','',0,1);\n" + strings.Join(extra, "\n")
	for name, text := range map[string]string{
		"db.sql": dump,
		"b.yaml": "key: b\ndomains: [b.test]\nsources: {dump: db.sql}\ntaxonomies: {category: {hugo: topics, terms: {news: [latest], dropped: []}}, series: {skip: true}}\n",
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
	spec.Forms = formsOfTestSite
	plan, err := BuildPlan(PlanArgs{SiteDir: dt.DirPath(dir), Specs: []*sitespec.Spec{spec}, Settings: testSettings(), httpClient: oldSite})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func shortcodeNames(plan *Plan) string {
	names, _ := plan.ShortcodeSummary()
	return strings.Join(names, ",")
}

func TestMediaShortcodes(t *testing.T) {
	const up = "/wp-content/uploads/2020/01/"
	thumb := `<div class="gallery-icon"><a href="` + up + `a.jpg"><img src="` + up + `a-150x150.jpg" alt="" width="150" height="150" loading="lazy"></a></div>` +
		`<figcaption class="wp-caption-text gallery-caption">A <em>red</em> barn</figcaption>`
	whole := `<img src="` + up + `b.png" alt="" loading="lazy">`
	one := `<audio class="wp-audio-shortcode" controls preload="none"><source type="audio/mpeg" src="` + up + `one.mp3"></audio>`
	for _, tt := range []struct {
		name, src string
		want      []string
		not       []string
		left      string // shortcodes still in the text
	}{
		{name: "gallery of what is attached", src: "Before.\n\n[gallery]\n\nAfter.",
			want: []string{"Before.\n\n" + `<div class="gallery gallery-columns-3 gallery-size-thumbnail" style="--columns: 3">` + "\n" + `<figure class="gallery-item">`, thumb, whole, "</div>\n\nAfter."}},
		{name: "ids give the order", src: `[gallery columns="2" link="none" ids="11,10" size="full"]`,
			want: []string{whole + "</div></figure>\n<figure", `gallery-columns-2`, `a.jpg" alt="" width="800" height="600"`}, not: []string{"<a "}},
		{name: "exclude and descending", src: `[gallery exclude="10" order="DESC"]`, want: []string{whole}, not: []string{"a.jpg"}},
		{name: "in a block", src: "<!-- wp:shortcode -->\n[gallery ids=\"11\"]\n<!-- /wp:shortcode -->", want: []string{whole}},
		{name: "another post's gallery", src: `[gallery id="2"]`, want: []string{"[gallery id"}, left: "gallery"},
		{name: "shown as code", src: "<code>[gallery]</code> [[gallery]]", not: []string{"<div"}},
		{name: "audio by address", src: `[audio mp3="http://b.test/x.mp3" ogg="http://b.test/x.ogg" loop="on" autoplay="false"][/audio]`,
			want: []string{`<audio class="wp-audio-shortcode" controls loop preload="none"><source type="audio/mpeg" src="/x.mp3"><source type="audio/ogg" src="/x.ogg"></audio>`}},
		{name: "audio attached", src: "[audio]", want: []string{one}},
		{name: "audio of another kind", src: `[audio src="http://b.test/x.mid"]`, want: []string{`<a href="/x.mid">http://b.test/x.mid</a>`}},
		{name: "video", src: `[video width="640" height="360" mp4="http://b.test/v.mp4" poster="http://b.test/v.jpg"]<track src="http://b.test/v.vtt">[/video]`,
			want: []string{`<video class="wp-video-shortcode" controls preload="metadata" width="640" height="360" poster="/v.jpg"><source type="video/mp4" src="/v.mp4"><track src="/v.vtt"></video>`}},
		{name: "video at YouTube", src: `[video src="https://youtu.be/dQw4w9WgXcQ"]`, want: []string{"{{< youtube dQw4w9WgXcQ >}}"}},
		{name: "playlist", src: `[playlist ids="13,12"]`,
			want: []string{`<ol class="wp-playlist wp-audio-playlist">` + "\n<li>Second song<br><audio", "<li>One &amp; only by Ada L<br>" + one}},
		{name: "playlist of videos", src: `[playlist type="video" tracknumbers="false"]`, want: []string{`<ul class="wp-playlist wp-video-playlist">`, "film.mp4"}},
		{name: "old caption", src: `[wp_caption align="alignnone" width="9" caption="Said <b>so</b>"]<img src="http://b.test/a.png" alt="">[/wp_caption]`,
			want: []string{`<figcaption>Said <b>so</b></figcaption>`}, not: []string{"wp_caption"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			plan := buildCorePlan(t, "", append(coreUploads(),
				corePost{id: 1, typ: "post", name: "p", title: "P", content: tt.src},
				corePost{id: 2, typ: "post", name: "q", title: "Q", status: "private"}))
			body := pageByID(t, plan, 1).Body
			for _, want := range tt.want {
				if !strings.Contains(strings.ReplaceAll(body, `\[`, "["), want) {
					t.Errorf("no %q in:\n%s", want, body)
				}
			}
			for _, not := range tt.not {
				if strings.Contains(body, not) {
					t.Errorf("%q in:\n%s", not, body)
				}
			}
			if got := shortcodeNames(plan); got != tt.left {
				t.Errorf("shortcodes left = %q, want %q", got, tt.left)
			}
		})
	}
}

func TestMediaShortcodeWarnsOfMissing(t *testing.T) {
	plan := buildCorePlan(t, "", append(coreUploads(), corePost{id: 1, typ: "post", name: "p", title: "P", content: `[gallery ids="10,12,99"]`}))
	if !strings.Contains(problems(plan), "[gallery]: the sources have no image 12, 99") {
		t.Errorf("problems:\n%s", problems(plan))
	}
}

func TestCoreBlocks(t *testing.T) {
	const comment = "INSERT INTO wp_comments VALUES " +
		"(5,1,'Bo & Co','x@b.test','','1.1.1.1','2020-02-01 00:00:00','2020-02-01 00:00:00','First!',0,'1','','comment',0,0)," +
		"(6,1,'Spam','','','','2020-03-01 00:00:00','2020-03-01 00:00:00','Buy',0,'spam','','comment',0,0)," +
		"(7,1,'Cy','','','','2020-02-02 00:00:00','2020-02-02 00:00:00','one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty more',0,'1','','comment',0,0);"
	src := `<!-- wp:block {"ref":3} /-->
<!-- wp:social-links --><ul class="wp-block-social-links"><!-- wp:social-link {"url":"github.com/x","service":"github"} /--><!-- wp:social-link {"url":"me@b.test","service":"mail","label":"Write"} /--><!-- wp:social-link {"service":"x"} /--></ul><!-- /wp:social-links -->
<!-- wp:latest-posts {"postsToShow":3,"displayPostDate":true,"categories":[{"id":7}]} /-->
<!-- wp:archives {"type":"yearly","showPostCounts":true} /-->
<!-- wp:categories /-->
<!-- wp:tag-cloud {"smallestFontSize":"1.5em"} /-->
<!-- wp:page-list {"parentPageID":4} /-->
<!-- wp:latest-comments {"commentsToShow":2} /-->
<!-- wp:latest-posts {"categories":[{"id":8}]} /-->
<!-- wp:categories {"taxonomy":"series"} /-->
<!-- wp:block {"ref":98} /-->
<!-- wp:search {"label":"Find"} /-->`
	plan := buildCorePlan(t, "", []corePost{
		{id: 1, typ: "post", name: "p", title: "P <i>1</i>", content: src},
		{id: 3, typ: "wp_block", name: "pattern", title: "Pattern", content: "<!-- wp:paragraph --><p>Call <b>us</b>.</p><!-- /wp:paragraph --><!-- wp:block {\"ref\":3} /-->"},
		{id: 4, typ: "page", name: "about", title: "About"},
	}, comment)
	body := pageByID(t, plan, 1).Body
	for _, want := range []string{
		"Call **us**.",
		"- [GitHub](https://github.com/x)\n- [Write](mailto:me@b.test)\n",
		`{{< valjean/latest-posts section="posts" count="3" taxonomy="topics" terms="latest" dates="true" >}}`,
		`{{< valjean/archives section="posts" type="yearly" counts="true" >}}`,
		`{{< valjean/categories taxonomy="topics" >}}`,
		`{{< valjean/tag-cloud taxonomy="tags" count="45" smallest="1.5" largest="22" unit="em" >}}`,
		`{{< valjean/page-list section="pages" root="/about/" >}}`,
		`<li>Cy on <a href="/p/#comment-7">`,
		`<time datetime="2020-02-02">February 2, 2020</time><p>one two three`, "twenty …</p>",
		`<li>Bo &amp; Co on`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Spam") {
		t.Errorf("a comment that wasn't approved is listed:\n%s", body)
	}
	names, _ := plan.DroppedBlockSummary()
	if got := strings.Join(names, ","); got != "block,categories,latest-posts,search" {
		t.Errorf("blocks left out = %s", got)
	}
	result, err := plan.Write(WriteArgs{Context: t.Context()})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"archives", "categories", "latest-posts", "page-list", "tag-cloud"} {
		if !strings.Contains(strings.Join(result.Files, " "), "layouts/shortcodes/valjean/"+name+".html") {
			t.Errorf("%s isn't among %v", name, result.Files)
		}
	}
}

// phpText serializes as PHP does; pairs are keys and values in turn.
func phpText(v any) string {
	switch v := v.(type) {
	case string:
		return fmt.Sprintf("s:%d:%q;", len(v), rawText(v))
	case int:
		return fmt.Sprintf("i:%d;", v)
	case bool:
		return map[bool]string{true: "b:1;", false: "b:0;"}[v]
	case []any:
		var b strings.Builder
		for _, item := range v {
			b.WriteString(phpText(item))
		}
		return fmt.Sprintf("a:%d:{%s}", len(v)/2, b.String())
	}
	return "N;"
}

// rawText is text that %q quotes without escaping it, as PHP does.
type rawText string

func (r rawText) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(`"` + string(r) + `"`)) }

func TestSidebars(t *testing.T) {
	options := ""
	for i, o := range [][2]any{
		{"sidebars_widgets", []any{
			"wp_inactive_widgets", []any{0, "meta-1"},
			"sidebar-1", []any{0, "search-2", 1, "recent-posts-3", 2, "text-2", 3, "text-3", 4, "media_image-2", 5, "media_gallery-2", 6, "media_audio-2", 7, "nav_menu-2", 8, "nav_menu-3", 9, "block-4", 10, "block-5", 11, "gone-7"},
			"Footer 1", []any{0, "categories-2", 1, "pages-2", 2, "custom_html-2", 3, "archives-2", 4, "tag_cloud-2"},
			"empty", []any{}, "array_version", 3,
		}},
		{"widget_search", []any{2, []any{"title", ""}}},
		{"widget_recent-posts", []any{3, []any{"title", "Read {{&", "number", 2, "show_date", true}, "_multiwidget", 1}},
		{"widget_text", []any{2, []any{"title", "", "text", "One\n\nTwo", "filter", true}, 3, []any{"title", "", "text", "Run <code>x</code>", "filter", false}}},
		{"widget_media_image", []any{2, []any{"title", "", "attachment_id", 10, "size", "thumbnail", "alt", "A barn", "link_url", "http://b.test/p/"}}},
		{"widget_media_gallery", []any{2, []any{"title", "Pics", "ids", []any{0, 11, 1, 10}, "columns", 2, "size", "full", "link_type", "none"}}},
		{"widget_media_audio", []any{2, []any{"title", "", "attachment_id", 12, "url", ""}}},
		{"widget_nav_menu", []any{2, []any{"title", "Go", "nav_menu", 30}, 3, []any{"title", "Lost", "nav_menu", 31}}},
		{"widget_block", []any{4, []any{"content", "<h2>New</h2><!-- wp:archives /-->"}, 5, []any{"content", "<!-- wp:heading --><h2>Find</h2><!-- /wp:heading --><!-- wp:search /-->"}}},
		{"widget_categories", []any{2, []any{"title", "", "count", 1}}},
		{"widget_pages", []any{2, []any{"title", "", "exclude", "4, 5"}}},
		{"widget_custom_html", []any{2, []any{"title", "", "content", "<b>One</b>\n\ntwo"}}},
		{"widget_archives", []any{2, []any{"title", "By month"}}},
		{"widget_tag_cloud", []any{2, []any{"title", "", "taxonomy", "series"}}},
	} {
		options += fmt.Sprintf(",(%d,%s,%s,'yes')", i+3, sqlText(o[0].(string)), sqlText(phpText(o[1])))
	}
	plan := buildCorePlan(t, options, append(coreUploads(),
		corePost{id: 1, typ: "post", name: "p", title: "P"},
		corePost{id: 4, typ: "page", name: "legal", title: "Legal"},
		corePost{id: 60, typ: "nav_menu_item", name: "60", title: "Home"}),
		"INSERT INTO wp_postmeta VALUES (90,60,'_menu_item_type','custom'),(91,60,'_menu_item_url','http://b.test/');",
		"INSERT INTO wp_terms VALUES (30,'Side','side',0),(31,'Lost','lost',0);",
		"INSERT INTO wp_term_taxonomy VALUES (30,30,'nav_menu','',0,1),(31,31,'nav_menu','',0,0);",
		"INSERT INTO wp_term_relationships VALUES (60,30,0);")
	if len(plan.Sidebars) != 2 {
		t.Fatalf("sidebars = %+v, problems:\n%s", plan.Sidebars, problems(plan))
	}
	side, foot := plan.Sidebars[0].Text(), plan.Sidebars[1].Text()
	for _, want := range []string{
		`{{ partial "valjean/sidebars/sidebar-1.html" . }}`,
		"<section class=\"widget widget_recent_entries\">\n<h2 class=\"widget-title\">Read {{ \"{{\" }}&amp;</h2>\n",
		"{{ site.Home.RenderString (dict \"display\" \"block\") `\n{{< valjean/latest-posts section=\"posts\" count=\"2\" dates=\"true\" >}}\n` }}\n</section>",
		"`\nOne\n\nTwo\n`",
		"\"Run `x`\" }}",
		`<a href="/p/"><img src="/wp-content/uploads/2020/01/a-150x150.jpg" alt="A barn"`,
		`gallery-columns-2 gallery-size-full`,
		`<source type="audio/mpeg" src="/wp-content/uploads/2020/01/one.mp3">`,
		`{{< valjean/menu name="main" >}}`,
		"## New\n\n{{< valjean/archives",
	} {
		if !strings.Contains(side, want) {
			t.Errorf("no %q in:\n%s", want, side)
		}
	}
	for _, want := range []string{
		`<h2 class="widget-title">Categories</h2>`, `counts="true"`, `exclude="/legal/"`, "{{ `\n<b>One</b>\n\ntwo\n` | safeHTML }}", `<h2 class="widget-title">By month</h2>`,
	} {
		if !strings.Contains(foot, want) {
			t.Errorf("no %q in:\n%s", want, foot)
		}
	}
	for _, want := range []string{
		`widgets left out of the WordPress theme's sidebar-1: Search, Search, Gone`,
		`widgets left out of the WordPress theme's sidebar-1: Navigation Menu "Lost"`,
		`widgets left out of the WordPress theme's Footer 1: Tag Cloud`,
	} {
		if !strings.Contains(problems(plan), want) {
			t.Errorf("no %q in:\n%s", want, problems(plan))
		}
	}
	for path := range map[string]bool{"a-150x150.jpg": true, "one.mp3": true} {
		if !slices.ContainsFunc(plan.Media, func(ref *MediaRef) bool { return strings.HasSuffix(ref.Path, path) }) {
			t.Errorf("%s isn't among the media", path)
		}
	}
	result, err := plan.Write(WriteArgs{Context: t.Context()})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"layouts/partials/valjean/sidebars/sidebar-1.html", "layouts/partials/valjean/sidebars/footer-1.html", "layouts/shortcodes/valjean/menu.html"} {
		if !slices.Contains(result.Files, name) {
			t.Errorf("%s isn't among %v", name, result.Files)
		}
	}
}

func TestListShortcodesAreNeverOverwritten(t *testing.T) {
	plan := buildCorePlan(t, "", []corePost{{id: 1, typ: "post", name: "p", title: "P", content: "<!-- wp:archives /-->"}})
	path := filepath.Join(string(plan.SiteDir), "layouts", "shortcodes", "valjean", "archives.html")
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(path, []byte("mine"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = plan.Write(WriteArgs{Context: t.Context()})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "mine" {
		t.Errorf("the edited shortcode is now %q (err %v)", got, err)
	}
}
