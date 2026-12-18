package migrate

import (
	"reflect"
	"testing"

	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

func TestCopyMeta(t *testing.T) {
	spec := &sitespec.Spec{Key: "s", Meta: map[string]string{
		"_yoast_wpseo_metadesc": "description",
		"subtitle":              "",
		"rating":                "",
		"related":               "",
		"tags_extra":            "extras",
		"settings":              "",
		"missing":               "",
	}}
	post := &wpsrc.Post{Meta: map[string][]string{
		"_yoast_wpseo_metadesc": {"From Yoast."},
		"subtitle":              {"  A subtitle  "},
		"rating":                {"42"},
		"related":               {"0042"},
		"tags_extra":            {"a", "", "b"},
		"settings":              {`a:1:{s:3:"foo";s:3:"bar";}`},
	}}
	p := &planner{plan: &Plan{}, metaKeys: map[string]*metaKey{}}
	e := &planned{site: &SitePlan{Spec: spec}, post: post, wpPath: "/x/"}
	fm := newFrontMatter()
	fm.Set("description", "From the excerpt.")
	p.copyMeta(e, fm)

	for field, want := range map[string]any{
		"description": "From Yoast.",
		"subtitle":    "A subtitle",
		"rating":      int64(42),
		"related":     "0042",
		"extras":      []any{"a", "b"},
		"settings":    nil,
		"missing":     nil,
	} {
		if got := fm.Get(field); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", field, got, want)
		}
	}
	if len(p.plan.Problems) != 1 || p.plan.Problems[0].Fatal {
		t.Errorf("problems = %+v, want one warning about settings", p.plan.Problems)
	}
}

func TestMetaReport(t *testing.T) {
	p := &planner{plan: &Plan{}, metaKeys: map[string]*metaKey{}}
	site := &SitePlan{Spec: &sitespec.Spec{Key: "s"}}
	p.countMeta(&planned{site: site, post: &wpsrc.Post{Meta: map[string][]string{"a": {"1"}, "b": {`a:0:{}`}}}})
	p.countMeta(&planned{site: site, post: &wpsrc.Post{Meta: map[string][]string{"b": {"x"}}}})
	p.plan.MetaKeys = p.sortedMetaKeys()
	want := "# Postmeta keys on converted posts. Copy one into front matter with meta: in the site file.\n" +
		"site\tkey\tposts\texample\n" +
		"s\tb\t2\t(serialized PHP)\n" +
		"s\ta\t1\t1\n"
	if got := string(p.plan.metaReport()); got != want {
		t.Errorf("report:\n%s\nwant:\n%s", got, want)
	}
}
