package sitespec

import (
	"fmt"
	"html"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// StarterArgs describes a site for a starter site file.
type StarterArgs struct {
	Key         string
	Domains     []string
	WXR         string
	Dump        string
	TablePrefix string
	// Terms maps WordPress taxonomy → term slug → number of items using it.
	Terms map[string]map[string]int
	// TermNames maps WordPress taxonomy → term slug → display name.
	TermNames map[string]map[string]string
	// Redash suggests turning on slug redashing.
	Redash bool
	// UndashedCount is how many posts redashing would rename.
	UndashedCount int
	// DNS is the text of the dns: part, from dns.Draft, or a comment.
	DNS string
}

// Starter returns the text of a commented starter site file.
func Starter(args StarterArgs) string {
	var b strings.Builder

	b.WriteString("# valjean site file. Edit it, then run `valjean check` and `valjean convert`\n")
	b.WriteString("# with this file's name. Every key is documented in the valjean README.\n\n")
	fmt.Fprintf(&b, "key: %s\n", yamlScalar(args.Key))
	b.WriteString("# Every host the site was served from; the first is where missing media is\n")
	b.WriteString("# downloaded from. Links to any of them become site-relative.\n")
	b.WriteString("domains:\n")
	for _, d := range args.Domains {
		fmt.Fprintf(&b, "  - %s\n", yamlScalar(d))
	}
	b.WriteString("sources:\n")
	writeOptional(&b, "  ", "wxr", args.WXR, "path/to/export.xml")
	writeOptional(&b, "  ", "dump", args.Dump, "path/to/database.sql")
	writeOptional(&b, "  ", "table_prefix", args.TablePrefix, "wp_")
	b.WriteString("  # A copy of the old web root; media is copied from here, else downloaded.\n")
	b.WriteString("  # docroot: path/to/public_html\n")
	b.WriteString("# post_types: [post, page]\n\n")
	writeTaxonomies(&b, args)
	b.WriteString("# author: is written for sites with more than one author, from the display name.\n")
	b.WriteString("# authors: sets the name by nicename (the slug in /author/x/), and turns author: on.\n")
	b.WriteString("# authors:\n#   jane-doe: Jane Doe\n\n")
	b.WriteString("# Postmeta copied into front matter: meta key: front matter field (empty keeps the key).\n")
	b.WriteString("# convert lists the keys your posts have in .valjean/meta-keys.tsv.\n")
	b.WriteString("# meta:\n#   _yoast_wpseo_metadesc: description\n#   subtitle: \"\"\n\n")
	b.WriteString("# Terms added to every item from this site, by Hugo taxonomy.\n")
	b.WriteString("# add_terms:\n#   categories: [archive]\n\n")
	if args.UndashedCount > 0 {
		fmt.Fprintf(&b, "# %d post(s) have slugs that are their title with the dashes squeezed out.\n", args.UndashedCount)
		b.WriteString("# redash gives them dashed slugs and keeps the old URLs as aliases.\n")
	}
	fmt.Fprintf(&b, "slugs:\n  redash: %t\n\n", args.Redash)
	b.WriteString("# Exceptions for single posts or pages, by their WordPress path.\n")
	b.WriteString("# items:\n")
	b.WriteString("#   - path: /about/\n#     action: draft            # or skip, or redirect (with to:)\n")
	b.WriteString("#   - path: /2010/hello-world/\n#     terms:\n#       categories: {add: [news], remove: [uncategorized]}\n\n")
	b.WriteString("# Redirects from outside WordPress.\n")
	b.WriteString("# redirects:\n#   exact: {/old-page/: /new-page/}\n")
	b.WriteString("#   rules: [{from: '^/blog/(.*)$', to: '/$1'}]\n")
	b.WriteString("#   files: [{path: old-urls.tsv, old: old, new: new}]\n")
	b.WriteString("#   # For `valjean redirects build`; see the README.\n")
	b.WriteString("#   old_urls: [{path: logged-paths.txt}]\n\n")
	b.WriteString(args.DNS)
	b.WriteString("# Real 301 redirects at Cloudflare for the old URLs; see the README.\n")
	b.WriteString("# services:\n#   bulk_redirects:\n#     file: .valjean/redirect-list.tsv\n")
	return b.String()
}

func writeOptional(b *strings.Builder, indent, key, value, example string) {
	if value == "" {
		fmt.Fprintf(b, "%s# %s: %s\n", indent, key, example)
		return
	}
	fmt.Fprintf(b, "%s%s: %s\n", indent, key, yamlScalar(value))
}

func writeTaxonomies(b *strings.Builder, args StarterArgs) {
	var names []string
	var slugs []string
	var counts map[string]int

	b.WriteString("# Each WordPress taxonomy, the Hugo taxonomy it becomes, and its terms.\n")
	b.WriteString("# Map an old slug to a new slug, to several ([a, b]), to another taxonomy\n")
	b.WriteString("# (tags:b), or to [] to drop it. Unlisted terms keep their slug, so delete\n")
	b.WriteString("# the lines you don't change. names: gives display names to new slugs.\n")
	b.WriteString("taxonomies:\n")
	for name := range args.Terms {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		counts = args.Terms[name]
		fmt.Fprintf(b, "  %s:\n    hugo: %s\n", yamlScalar(name), yamlScalar(DefaultHugoTaxonomy(name)))
		if len(counts) == 0 {
			continue
		}
		b.WriteString("    terms:\n")
		slugs = slugs[:0]
		for slug := range counts {
			slugs = append(slugs, slug)
		}
		sort.Strings(slugs)
		for _, slug := range slugs {
			fmt.Fprintf(b, "      %s: %s  # %d, %s\n", yamlScalar(slug), yamlScalar(slug),
				counts[slug], strings.ReplaceAll(html.UnescapeString(args.TermNames[name][slug]), "\n", " "))
		}
	}
	b.WriteString("\n")
}

// yamlScalar renders s as a YAML scalar, quoting only when needed.
func yamlScalar(s string) (out string) {
	var data []byte
	var err error

	data, err = yaml.Marshal(s)
	if err != nil {
		out = fmt.Sprintf("%q", s)
		goto end
	}
	out = strings.TrimSuffix(string(data), "\n")
end:
	return out
}
