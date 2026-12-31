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

// Starter returns the text of a starter site file: what every site needs, and
// nothing about settings that only some do, which are in the README.
func Starter(args StarterArgs) string {
	var b strings.Builder

	b.WriteString("# What Valjean knows about your WordPress site. Check the domains, categories\n")
	b.WriteString("# and tags, then run `valjean check` with this file's name.\n")
	b.WriteString("# Everything else you can set: https://github.com/newclarity/valjean#site-file\n\n")
	fmt.Fprintf(&b, "key: %s\n\n", yamlScalar(args.Key))
	b.WriteString("# Every address the site has had, the current one first.\n")
	b.WriteString("domains:\n")
	for _, d := range args.Domains {
		fmt.Fprintf(&b, "  - %s\n", yamlScalar(d))
	}
	b.WriteString("\n# Your WordPress export, database dump or both.\n")
	b.WriteString("sources:\n")
	writeSource(&b, "wxr", args.WXR)
	writeSource(&b, "dump", args.Dump)
	writeSource(&b, "table_prefix", args.TablePrefix)
	b.WriteString("\n")
	writeTaxonomies(&b, args)
	if args.UndashedCount > 0 {
		fmt.Fprintf(&b, "# %d post(s) have slugs that lost their dashes. true puts the dashes back and\n", args.UndashedCount)
		b.WriteString("# redirects the old URLs.\n")
		fmt.Fprintf(&b, "slugs:\n  redash: %t\n\n", args.Redash)
	}
	b.WriteString(args.DNS)
	return b.String()
}

func writeSource(b *strings.Builder, key, value string) {
	if value != "" {
		fmt.Fprintf(b, "  %s: %s\n", key, yamlScalar(value))
	}
}

func writeTaxonomies(b *strings.Builder, args StarterArgs) {
	var names []string
	var slugs []string
	var counts map[string]int

	if len(args.Terms) == 0 {
		return
	}
	b.WriteString("# Your categories and tags, as old: new. Change the right side to rename one,\n")
	b.WriteString("# or make it [] to drop it.\n")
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
