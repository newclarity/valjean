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
	// PostTypes maps each custom post type that had pages of its own to its
	// number of published items.
	PostTypes map[string]int
	// Menus are the site's WordPress menus.
	Menus []StarterMenu
	// Forms is set for a site with a form that may convert.
	Forms bool
	// Redash suggests turning on slug redashing.
	Redash bool
	// UndashedCount is how many posts redashing would rename.
	UndashedCount int
	// DNS is the text of the dns: part, from dns.Draft, or a comment.
	DNS string
	// Full adds every other setting, commented out.
	Full bool
}

// StarterMenu is one WordPress menu.
type StarterMenu struct {
	Slug string
	// Name is what Valjean would name the Hugo menu.
	Name    string
	Entries int
	// Places are where the theme showed it.
	Places []string
}

// setting is part of a site file that Starter writes only when asked for all
// of it, commented out.
type setting struct {
	note string
	yaml string
}

// moreSources goes inside sources:.
var moreSources = []setting{
	{"A copy of the old web root. Media comes from here, or else from the live site.", "docroot: public_html"},
	{"Only when the site served its uploads from another path.", "uploads_url_path: /wp-content/uploads/"},
}

// moreTaxonomies goes inside taxonomies:, as examples of what a taxonomy takes.
var moreTaxonomies = []setting{
	{"More that a taxonomy can do: rename a term, give it several, drop it, name a new slug.", `category:
  terms:
    tutorials: how-to
    golang: [go, tags:golang]
    uncategorized: []
  names:
    how-to: How-To`},
	{"Leave out a whole taxonomy.", "post_format:\n  skip: true"},
}

// morePostTypes is for a site that has no custom post types to list.
var morePostTypes = setting{"The post types to convert. Add your custom post types.", "post_types: [post, page]"}

// moreMenus is for a site that has no menus to list.
var moreMenus = setting{"Names for your menus, as WordPress slug: Hugo menu. [] drops one.", `menus:
  site-menu: main
  old-menu: []`}

// formsNote is above the forms: part.
const formsNote = "Web3Forms e-mails your contact form's messages to you. Get a free key at\nhttps://web3forms.com and paste it here."

// moreForms goes inside forms:.
var moreForms = setting{"Settings for one form, by the name that check shows.", `each:
  # A form that goes to another address needs that address's own key.
  request-a-quote: {key: ""}
  # [] drops a form.
  old-survey: []`}

// moreSettings are the rest of a site file's parts, in the README's order.
var moreSettings = []setting{
	{"Terms to add to every page, by Hugo taxonomy.", "add_terms:\n  categories: [archive]"},
	{"Authors' names, by the slug in their /author/ URL.", "authors:\n  jane-doe: Jane Doe"},
	{"Extra fields to copy into front matter, as WordPress key: Hugo field. An empty\nfield keeps the key. convert lists your keys in .valjean/meta-keys.tsv.", `meta:
  _yoast_wpseo_metadesc: description
  subtitle: ""`},
	{"Exceptions for single posts and pages, by WordPress path or post ID.\naction is draft, skip or redirect. set replaces an item's terms.", `items:
  - path: /about/
    action: draft
  - path: /sample-page/
    action: redirect
    to: /
  - path: /2010/hello-world/
    url: /hello/
    terms:
      categories: {add: [news], remove: [uncategorized]}
      tags: {set: [welcome]}
    front_matter:
      featured: true
  - id: 42
    url: /hello-2/`},
	{"Redirects from outside WordPress. rules are regular expressions, and files are\nTSV files. The keys from old_urls on are for `valjean redirects build`.", `redirects:
  exact:
    /old-page/: /new-page/
  rules:
    - {from: '/blog(/.*)', to: '/$1'}
  files:
    - {path: old-urls.tsv, old: old_url, new: new_path}
  old_urls:
    - {path: logged-paths.txt}
    - {path: older-blog.tsv, column: url}
  skip:
    - '^/wp-'
  term_pages:
    tags: /archive/tags/`},
}

// moreServices goes after the dns: part.
var moreServices = setting{"Redirects at Cloudflare, for `valjean services`. What each key does:\nhttps://github.com/newclarity/valjean#cloudflare-redirects", `services:
  domain: example.com
  config_dir: valjean
  host: {provider: github-pages}
  dns: {provider: cloudflare}
  analytics: {provider: cloudflare}
  cloudflare: {plan: free}
  bulk_redirects:
    file: .valjean/redirect-list.tsv
    list: example_com_old_urls
    ref: example_com_old_urls
    live_checks: ['^/[0-9]{4}/']
  wildcard_redirects:
    - ref: old-feeds
      description: Old WordPress feeds
      path: ['*/feed', '*/feed/*']
      except: [/feed, /feed/]
      target: /feed/
      same_host: true
      live_check: /comments/feed/
  remove_redirects: [old-rule]`}

// Starter returns the text of a starter site file: what every site needs, and
// nothing about settings that only some do, unless args.Full asks for them.
func Starter(args StarterArgs) string {
	var b strings.Builder

	b.WriteString("# What Valjean knows about your WordPress site. Check the domains, categories\n")
	b.WriteString("# and tags, then run `valjean check` with this file's name.\n")
	b.WriteString("# Everything else you can set: https://github.com/newclarity/valjean#site-file\n")
	if args.Full {
		b.WriteString("# A setting that starts with # does nothing until you take the # away.\n")
	}
	b.WriteString("\n")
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
	if args.Full {
		writeSettings(&b, "  ", moreSources)
	}
	b.WriteString("\n")
	writePostTypes(&b, args)
	writeTaxonomies(&b, args)
	writeMenus(&b, args)
	writeForms(&b, args)
	if args.UndashedCount > 0 || args.Full {
		fmt.Fprintf(&b, "# %d post(s) have slugs that lost their dashes. true puts the dashes back and\n", args.UndashedCount)
		b.WriteString("# redirects the old URLs.\n")
		fmt.Fprintf(&b, "slugs:\n  redash: %t\n\n", args.Redash)
	}
	if args.Full {
		for _, s := range moreSettings {
			writeSettings(&b, "", []setting{s})
			b.WriteString("\n")
		}
	}
	b.WriteString(args.DNS)
	if args.Full {
		writeSettings(&b, "", []setting{moreServices})
	}
	return b.String()
}

// writeSettings writes each setting commented out, after its note.
func writeSettings(b *strings.Builder, indent string, settings []setting) {
	for _, s := range settings {
		for _, line := range strings.Split(s.note+"\n"+s.yaml, "\n") {
			b.WriteString(indent + "# " + line + "\n")
		}
	}
}

func writeSource(b *strings.Builder, key, value string) {
	if value != "" {
		fmt.Fprintf(b, "  %s: %s\n", key, yamlScalar(value))
	}
}

// writePostTypes offers a site's custom post types, which only its owner can
// tell the use of: many belong to plugins. A site without any needs no choice.
func writePostTypes(b *strings.Builder, args StarterArgs) {
	var names []string

	if len(args.PostTypes) == 0 && args.Full {
		writeSettings(b, "", []setting{morePostTypes})
		b.WriteString("\n")
	}
	if len(args.PostTypes) == 0 {
		return
	}
	for name := range args.PostTypes {
		names = append(names, name)
	}
	sort.Strings(names)
	b.WriteString("# The post types to convert. Your site has more, from its plugins or theme.\n")
	b.WriteString("# Take the first # away from each one you want to keep.\n")
	b.WriteString("post_types:\n  - post\n  - page\n")
	for _, name := range names {
		fmt.Fprintf(b, "  # - %s  # items: %d\n", yamlScalar(name), args.PostTypes[name])
	}
	b.WriteString("\n")
}

func writeTaxonomies(b *strings.Builder, args StarterArgs) {
	var names []string
	var slugs []string
	var counts map[string]int

	if len(args.Terms) == 0 && !args.Full {
		return
	}
	if len(args.Terms) == 0 {
		writeSettings(b, "", []setting{{"Your export has no categories or tags. To set up some:", "taxonomies:"}})
		writeSettings(b, "  ", moreTaxonomies)
		b.WriteString("\n")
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
	if args.Full {
		writeSettings(b, "  ", moreTaxonomies)
	}
	b.WriteString("\n")
}

// writeMenus lists the menus. A site's only menu needs no choice.
func writeMenus(b *strings.Builder, args StarterArgs) {
	var hasMain bool

	if len(args.Menus) == 0 && args.Full {
		writeSettings(b, "", []setting{moreMenus})
		b.WriteString("\n")
	}
	if len(args.Menus) == 0 || len(args.Menus) == 1 && !args.Full {
		return
	}
	for _, m := range args.Menus {
		hasMain = hasMain || m.Name == "main"
	}
	b.WriteString("# Your menus, as old: new. Most Hugo themes show the one named main at the top.\n")
	if !hasMain {
		b.WriteString("# Valjean can't tell which one that is, so change its right side to main.\n")
	}
	b.WriteString("# Make the right side [] to drop a menu.\n")
	b.WriteString("menus:\n")
	for _, m := range args.Menus {
		fmt.Fprintf(b, "  %s: %s  # entries: %d", yamlScalar(m.Slug), yamlScalar(m.Name), m.Entries)
		if len(m.Places) > 0 {
			b.WriteString("; shown in: " + strings.ReplaceAll(strings.Join(m.Places, ", "), "\n", " "))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
}

// writeForms asks for the key that a site's forms need. A site without a form
// needs none.
func writeForms(b *strings.Builder, args StarterArgs) {
	switch {
	case args.Forms:
		b.WriteString("# " + strings.ReplaceAll(formsNote, "\n", "\n# ") + "\nforms:\n  key: \"\"\n")
		if args.Full {
			writeSettings(b, "  ", []setting{moreForms})
		}
	case args.Full:
		writeSettings(b, "", []setting{{formsNote, "forms:\n  key: \"\"\n  # " +
			moreForms.note + "\n  " + strings.ReplaceAll(moreForms.yaml, "\n", "\n  ")}})
	default:
		return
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
