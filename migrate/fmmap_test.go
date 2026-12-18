package migrate

import (
	"reflect"
	"strings"
	"testing"

	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

func TestMapFrontMatter(t *testing.T) {
	for _, tc := range []struct {
		preset string
		rename map[string]string
		drop   []string
		want   string
	}{
		{"", nil, nil, "title,description,images,wp_guid"},
		{PresetPaperMod, nil, nil, "title,description,images,wp_guid,cover"},
		{PresetStack, map[string]string{"description": "summary"}, []string{"wp_guid"}, "title,summary,images,image"},
		{PresetAnanke, map[string]string{"missing": "x"}, nil, "title,description,images,wp_guid,featured_image"},
		{PresetBlowfish, map[string]string{"images": "title"}, nil, "description,title,wp_guid,featureimage"},
	} {
		page := &Page{frontMatter: newFrontMatter()}
		page.frontMatter.Set("title", "T")
		page.frontMatter.Set("description", "D")
		page.frontMatter.Set("images", []string{"/a.jpg"})
		page.frontMatter.Set("wp_guid", "G")
		plan := &Plan{Settings: Settings{FrontMatterPreset: tc.preset, FrontMatterRename: tc.rename, FrontMatterDrop: tc.drop}}
		plan.mapFrontMatter(page)
		if got := strings.Join(page.frontMatter.keys, ","); got != tc.want {
			t.Errorf("%s %v %v: keys = %s, want %s", tc.preset, tc.rename, tc.drop, got, tc.want)
		}
	}
	page := &Page{frontMatter: newFrontMatter()}
	page.frontMatter.Set("images", []string{"cover.jpg"})
	(&Plan{Settings: Settings{FrontMatterPreset: PresetPaperMod}}).mapFrontMatter(page)
	if got := page.frontMatter.Get("cover"); !reflect.DeepEqual(got, map[string]any{"image": "cover.jpg"}) {
		t.Errorf("papermod cover = %#v", got)
	}
}

func TestPostAuthor(t *testing.T) {
	src := wpsrc.NewSite()
	src.Authors = map[int]string{1: "jane", 2: "joe"}
	src.AuthorNames = map[int]string{1: "Jane Doe"}
	mk := func(authors map[string]string, ids ...int) (p *planner, es []*planned) {
		sp := &SitePlan{Spec: &sitespec.Spec{Key: "s", Authors: authors}, Source: &wpsrc.LoadResult{Site: src}}
		p = &planner{authors: map[*SitePlan]int{}}
		for _, id := range ids {
			e := &planned{site: sp, post: &wpsrc.Post{Author: id}}
			p.entries = append(p.entries, e)
			es = append(es, e)
		}
		return p, es
	}
	p, es := mk(nil, 1, 1)
	if got := p.postAuthor(es[0]); got != "" {
		t.Errorf("one author: %q, want none", got)
	}
	p, es = mk(nil, 1, 2)
	if a, b := p.postAuthor(es[0]), p.postAuthor(es[1]); a != "Jane Doe" || b != "joe" {
		t.Errorf("two authors: %q, %q", a, b)
	}
	p, es = mk(map[string]string{"jane": "J. Doe"}, 1)
	if got := p.postAuthor(es[0]); got != "J. Doe" {
		t.Errorf("mapped: %q", got)
	}
}
