package migrate

import (
	"sort"
	"strings"
	"unicode"

	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

// formatTaxonomy is where WordPress keeps a post's format, such as aside or
// quote. The format goes to front matter as it is, unless a site file maps or
// skips the taxonomy.
const formatTaxonomy = "post_format"

// postFormat is a post's format, or "" for the standard one, which WordPress
// doesn't record.
func postFormat(post *wpsrc.Post) (format string) {
	for _, ref := range post.Terms {
		if ref.Taxonomy == formatTaxonomy {
			format = strings.TrimPrefix(ref.Slug, "post-format-")
			break
		}
	}
	return format
}

// internalTaxonomies are WordPress taxonomies that never become Hugo terms
// unless a site file maps them.
var internalTaxonomies = map[string]bool{
	"nav_menu":              true,
	"link_category":         true,
	formatTaxonomy:          true,
	"wp_theme":              true,
	"wp_template_part_area": true,
	"wp_pattern_category":   true,
}

// terms holds a page's terms: Hugo taxonomy → slugs in the order added.
type terms map[string][]string

func (t terms) add(tax, slug string) {
	for _, s := range t[tax] {
		if s == slug {
			return
		}
	}
	t[tax] = append(t[tax], slug)
}

func (t terms) remove(tax, slug string) {
	var out []string

	for _, s := range t[tax] {
		if s != slug {
			out = append(out, s)
		}
	}
	t[tax] = out
}

// sorted returns the taxonomy names in order.
func (t terms) sorted() (names []string) {
	for name := range t {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// termTarget is one place an old term goes.
type termTarget struct {
	tax  string
	slug string
}

// termMapper applies a site file's taxonomy mapping.
type termMapper struct {
	spec *sitespec.Spec
	site *wpsrc.Site
	// names is the plan's shared Hugo taxonomy → slug → display name.
	names map[string]map[string]string
	// explicit is every site file's names:, by Hugo taxonomy.
	explicit map[string]map[string]string
}

// hugoTaxonomy returns where a WordPress taxonomy's terms go, or "".
func (m *termMapper) hugoTaxonomy(wpTax string) (name string) {
	var tax *sitespec.Taxonomy

	tax = m.spec.Taxonomies[wpTax]
	if tax == nil && internalTaxonomies[wpTax] {
		goto end
	}
	name = m.spec.HugoTaxonomy(wpTax)
end:
	return name
}

// targets returns where one WordPress term goes; none means dropped.
func (m *termMapper) targets(wpTax, slug string) (out []termTarget) {
	var hugoTax, t string
	var tax *sitespec.Taxonomy
	var mapped, found sitespec.Targets
	var ok bool
	var i int

	hugoTax = m.hugoTaxonomy(wpTax)
	if hugoTax == "" {
		goto end
	}
	tax = m.spec.Taxonomies[wpTax]
	mapped = sitespec.Targets{slug}
	if tax != nil {
		found, ok = tax.Terms[slug]
	}
	if ok {
		mapped = found
	}
	for _, t = range mapped {
		i = strings.Index(t, ":")
		if i < 0 {
			out = append(out, termTarget{tax: hugoTax, slug: t})
			continue
		}
		out = append(out, termTarget{tax: t[:i], slug: t[i+1:]})
	}
end:
	return out
}

// postTerms maps a post's WordPress terms, adds the site's add_terms and
// applies the item's edits.
func (m *termMapper) postTerms(post *wpsrc.Post, item *sitespec.Item) (out terms) {
	var refs map[termTarget]wpsrc.TermRef

	out = terms{}
	refs = map[termTarget]wpsrc.TermRef{}
	for _, ref := range post.Terms {
		for _, t := range m.targets(ref.Taxonomy, ref.Slug) {
			out.add(t.tax, t.slug)
			refs[t] = ref
		}
	}
	for tax, slugs := range m.spec.AddTerms {
		for _, slug := range slugs {
			out.add(tax, slug)
		}
	}
	if item != nil {
		for tax, edit := range item.Terms {
			m.edit(out, tax, edit)
		}
	}
	// Name only the terms the page keeps, so a term every page dropped gets
	// no empty term page.
	for tax, slugs := range out {
		sort.Strings(slugs)
		for _, slug := range slugs {
			m.name(termTarget{tax: tax, slug: slug}, refs[termTarget{tax: tax, slug: slug}])
		}
	}
	return out
}

func (m *termMapper) edit(out terms, tax string, edit *sitespec.TermEdit) {
	if edit == nil {
		return
	}
	if edit.Set != nil {
		out[tax] = nil
		for _, slug := range *edit.Set {
			out.add(tax, slug)
		}
	}
	for _, slug := range edit.Add {
		out.add(tax, slug)
	}
	for _, slug := range edit.Remove {
		out.remove(tax, slug)
	}
}

// name records a Hugo term's display name: an explicit names: entry wins,
// then the first name found: the WordPress name of an unrenamed term, a
// WordPress name for the same slug, or a name made from the slug.
func (m *termMapper) name(t termTarget, ref wpsrc.TermRef) {
	var names map[string]string
	var name string

	names = m.names[t.tax]
	if names == nil {
		names = map[string]string{}
		m.names[t.tax] = names
	}
	name = m.explicit[t.tax][t.slug]
	switch {
	case name != "":
	case names[t.slug] != "":
		goto end
	case ref.Slug == t.slug && ref.Name != "":
		name = decodeEntities(ref.Name)
	default:
		name = m.wpName(t.slug)
	}
	names[t.slug] = name
end:
	return
}

// wpName finds a WordPress name for a slug in any taxonomy of the site.
func (m *termMapper) wpName(slug string) (name string) {
	var wpTaxes []string

	for wpTax := range m.site.TermNames {
		wpTaxes = append(wpTaxes, wpTax)
	}
	sort.Strings(wpTaxes)
	for _, wpTax := range wpTaxes {
		name = m.site.TermNames[wpTax][slug]
		if name != "" {
			name = decodeEntities(name)
			goto end
		}
	}
	name = humanize(slug)
end:
	return name
}

// humanize makes "web-design" into "Web Design".
func humanize(slug string) string {
	var words []string
	var r []rune

	words = strings.FieldsFunc(slug, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		r = []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// explicitNames gathers every site file's names: by Hugo taxonomy.
func explicitNames(specs []*sitespec.Spec) (out map[string]map[string]string) {
	var hugoTax string

	out = map[string]map[string]string{}
	for _, spec := range specs {
		for wpTax, tax := range spec.Taxonomies {
			if tax == nil {
				continue
			}
			hugoTax = spec.HugoTaxonomy(wpTax)
			if out[hugoTax] == nil {
				out[hugoTax] = map[string]string{}
			}
			for slug, name := range tax.Names {
				out[hugoTax][slug] = name
			}
		}
	}
	return out
}
