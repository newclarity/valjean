package wpsrc

import (
	"net/url"
	"regexp"
	"strings"
)

// RewriteRulesOption holds the address patterns WordPress worked out for
// every post type and taxonomy, those that plugins and themes add included.
const RewriteRulesOption = "rewrite_rules"

// TypeRewrite is where WordPress showed the posts of one custom post type.
type TypeRewrite struct {
	// Single is set when the rules say where each post was: under Base.
	Single bool
	// Base is the path before a post's slug, without slashes at its ends:
	// "shop" for /shop/mug/.
	Base string
	// Nested is set when a post's address has its parents' slugs in it.
	Nested bool
	// Archive is the path of the type's list page, or "" when it had none.
	Archive string
}

// Rewrites is what a site's rewrite rules say about its own post types and
// taxonomies.
type Rewrites struct {
	// Found is set when the site had any rules.
	Found bool
	// Types has every post type a rule is for, even when none says where its
	// posts were.
	Types map[string]TypeRewrite
	// Taxonomies maps a taxonomy to the path before its terms' slugs.
	Taxonomies map[string]string
}

var (
	// reSingleRule is the address of one post. Its last group is the page
	// number of a post split into pages, as older WordPress versions and as
	// newer ones write it.
	reSingleRule = regexp.MustCompile(`^\^?([^()\[\]{}*+?|\\^$]*)(\(\[\^/\]\+\)|\(\.\+\?\))(?:\(\?:/\(\[0-9\]\+\)\)\?|\(/\[0-9\]\+\)\?)/\?\$$`)
	// reTermRule is the address of one term.
	reTermRule = regexp.MustCompile(`^\^?([^()\[\]{}*+?|\\^$]*)(?:\(\[\^/\]\+\)|\(\.\+\?\))/\?\$$`)
	// reArchiveRule is an address with nothing that varies.
	reArchiveRule = regexp.MustCompile(`^\^?([^()\[\]{}*+?|\\^$]+)/\?\$$`)
)

const (
	nestedGroup = "(.+?)"
	firstMatch  = "$matches[1]"
)

// Rewrites reads the site's rewrite rules, which only a dump has. Of several
// rules for one thing the first counts, as in WordPress. A rule that needs
// more than a slug, such as /shop/<category>/<slug>/, is passed over.
func (s *Site) Rewrites() (r *Rewrites) {
	var v any
	var rules PHPArray

	r = s.rewrites
	if r != nil {
		goto end
	}
	r = &Rewrites{Types: map[string]TypeRewrite{}, Taxonomies: map[string]string{}}
	s.rewrites = r
	v, _ = ParsePHP(s.Options[RewriteRulesOption])
	rules, _ = v.(PHPArray)
	for _, rule := range rules {
		query, ok := rule.Value.(string)
		if ok {
			r.Found = true
			r.add(rule.Key, query)
		}
	}
end:
	return r
}

// add reads one rule: an address pattern and the query it stands for, such
// as "shop/([^/]+)(?:/([0-9]+))?/?$" and
// "index.php?product=$matches[1]&page=$matches[2]".
func (r *Rewrites) add(pattern, query string) {
	var vars url.Values
	var err error
	var m []string
	var name string
	var tr TypeRewrite
	var ok bool

	_, query, _ = strings.Cut(query, "?")
	vars, err = url.ParseQuery(query)
	if err != nil {
		return
	}
	// Only a post has a page number of its own, so its type is among the
	// names here. The other names do no harm: no type is called that.
	if vars.Has("page") {
		r.Types[vars.Get("post_type")] = r.Types[vars.Get("post_type")]
		for key := range vars {
			r.Types[key] = r.Types[key]
		}
	}
	m = reArchiveRule.FindStringSubmatch(pattern)
	if m != nil {
		name = vars.Get("post_type")
		tr = r.Types[name]
		if len(vars) == 1 && name != "" && tr.Archive == "" {
			tr.Archive = strings.Trim(m[1], "/")
			r.Types[name] = tr
		}
		return
	}
	m = reSingleRule.FindStringSubmatch(pattern)
	if m != nil && vars.Has("page") {
		vars.Del("page")
		name = matchedName(vars, "post_type", "pagename", "name")
		tr = r.Types[name]
		if name != "" && !tr.Single {
			tr.Single, tr.Base, tr.Nested = true, strings.Trim(m[1], "/"), m[2] == nestedGroup
			r.Types[name] = tr
		}
		return
	}
	m = reTermRule.FindStringSubmatch(pattern)
	if m != nil {
		name = matchedName(vars, "taxonomy", "term")
		_, ok = r.Taxonomies[name]
		if name != "" && !ok {
			r.Taxonomies[name] = strings.Trim(m[1], "/")
		}
	}
}

// matchedName is the post type or taxonomy a rule's query looks a slug up in,
// or "". WordPress writes product=<slug>, or post_type=product&name=<slug>
// for a type registered without a query variable of its own.
func matchedName(vars url.Values, kind string, slugVars ...string) (name string) {
	switch len(vars) {
	case 1:
		for key := range vars {
			if vars.Get(key) == firstMatch {
				name = key
			}
		}
	case 2:
		for _, key := range slugVars {
			if vars.Get(key) == firstMatch {
				name = vars.Get(kind)
			}
		}
	}
	return name
}
