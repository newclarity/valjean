package wpsrc

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// phpRules serializes rewrite rules, given as pattern, query, pattern, ….
func phpRules(rules ...string) string {
	var b strings.Builder

	for _, r := range rules {
		fmt.Fprintf(&b, `s:%d:"%s";`, len(r), r)
	}
	return fmt.Sprintf("a:%d:{%s}", len(rules)/2, b.String())
}

func TestRewrites(t *testing.T) {
	site := NewSite()
	site.Options[RewriteRulesOption] = phpRules(
		"shop/?$", "index.php?post_type=product",
		"shop/feed/(feed|rdf|rss|rss2|atom)/?$", "index.php?post_type=product&feed=$matches[1]",
		"shop/page/([0-9]{1,})/?$", "index.php?post_type=product&paged=$matches[1]",
		"shop/[^/]+/attachment/([^/]+)/?$", "index.php?attachment=$matches[1]",
		"shop/([^/]+)/embed/?$", "index.php?product=$matches[1]&embed=true",
		"shop/([^/]+)(?:/([0-9]+))?/?$", "index.php?product=$matches[1]&page=$matches[2]",
		"later/([^/]+)(?:/([0-9]+))?/?$", "index.php?product=$matches[1]&page=$matches[2]",
		"help/docs/(.+?)(?:/([0-9]+))?/?$", "index.php?doc=$matches[1]&page=$matches[2]",
		"old/([^/]+)(/[0-9]+)?/?$", "index.php?post_type=older&pagename=$matches[1]&page=$matches[2]",
		"tour/(.+?)/([^/]+)(?:/([0-9]+))?/?$", "index.php?region=$matches[1]&tour=$matches[2]&page=$matches[3]",
		"brand/([^/]+)/?$", "index.php?product_brand=$matches[1]",
		"kind/(.+?)/?$", "index.php?taxonomy=doc_kind&term=$matches[1]",
		"([^/]+)(?:/([0-9]+))?/?$", "index.php?name=$matches[1]&page=$matches[2]",
	)
	r := site.Rewrites()
	for name, want := range map[string]TypeRewrite{
		"product": {Single: true, Base: "shop", Archive: "shop"},
		"doc":     {Single: true, Base: "help/docs", Nested: true},
		"older":   {Single: true, Base: "old"},
		"tour":    {},
	} {
		got, ok := r.Types[name]
		if !ok || got != want {
			t.Errorf("Types[%q] = %+v, %t, want %+v", name, got, ok, want)
		}
	}
	want := map[string]string{"product_brand": "brand", "doc_kind": "kind"}
	if !reflect.DeepEqual(r.Taxonomies, want) {
		t.Errorf("Taxonomies = %v, want %v", r.Taxonomies, want)
	}
}

func TestRewritesWithoutRules(t *testing.T) {
	for _, value := range []string{"", "a:1:{damaged", `s:1:"x";`} {
		site := NewSite()
		site.Options[RewriteRulesOption] = value
		if r := site.Rewrites(); r.Found || len(r.Types) != 0 {
			t.Errorf("Rewrites() of %q = %+v", value, r)
		}
	}
}
