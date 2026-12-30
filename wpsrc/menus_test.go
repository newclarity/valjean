package wpsrc

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mikeschinkel/go-dt"
)

func TestWXRTermIDsAndMenuOrder(t *testing.T) {
	const wxr = `<?xml version="1.0"?><rss xmlns:wp="http://wordpress.org/export/1.2/"><channel>
<wp:category><wp:term_id>7</wp:term_id><wp:category_nicename>news</wp:category_nicename><wp:cat_name>News</wp:cat_name></wp:category>
<wp:term><wp:term_id>9</wp:term_id><wp:term_taxonomy>nav_menu</wp:term_taxonomy><wp:term_slug>main-menu</wp:term_slug><wp:term_name>Main</wp:term_name></wp:term>
<item><wp:post_id>3</wp:post_id><wp:menu_order>4</wp:menu_order><wp:post_type>nav_menu_item</wp:post_type></item>
</channel></rss>`
	fp := filepath.Join(t.TempDir(), "x.xml")
	err := os.WriteFile(fp, []byte(wxr), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	site, err := LoadWXR(dt.Filepath(fp))
	if err != nil {
		t.Fatal(err)
	}
	if site.TermSlugs[CategoryTaxonomy][7] != "news" || site.TermSlugs[MenuTaxonomy][9] != "main-menu" {
		t.Errorf("term slugs = %v", site.TermSlugs)
	}
	if site.Posts[3].MenuOrder != 4 {
		t.Errorf("menu order = %d", site.Posts[3].MenuOrder)
	}
}
