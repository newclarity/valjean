package migrate

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	// reShortcode finds an opening shortcode tag: [name], [name attr="x"] or
	// [name/].
	reShortcode = regexp.MustCompile(`\[([a-z][a-z0-9_-]*)(\s[^\[\]]*)?(/?)\]`)
	// reAloneOnLine is a line holding nothing but one tag, perhaps in <p>.
	reAloneOnLine = regexp.MustCompile(`(?m)^\s*(?:<p[^>]*>)?\s*\[([a-z][a-z0-9_-]*)\]\s*(?:</p>)?\s*$`)
	// reCodeHTML is inline or block code, whose text is never a shortcode.
	reCodeHTML = regexp.MustCompile(`(?is)<code\b.*?</code>`)
)

// convertedShortcodes are the shortcodes valjean converts.
var convertedShortcodes = func() (m map[string]bool) {
	m = map[string]bool{"caption": true, "wp_caption": true, "footnotes": true, "embed": true}
	for _, t := range codeTags {
		m[t] = true
	}
	return m
}()

// Shortcode is one unconverted shortcode in one page.
type Shortcode struct {
	Name string
	Site string
	Path string // the page's new path
	Uses int
}

// findShortcodes records the shortcodes a post's content uses that valjean
// leaves as they are.
func (p *planner) findShortcodes(e *planned, content string) {
	var counts map[string]int
	var names []string

	content = reCodeSC.ReplaceAllString(content, "")
	content = rePre.ReplaceAllString(content, "")
	content = reCodeHTML.ReplaceAllString(content, "")
	counts = map[string]int{}
	for _, m := range reShortcode.FindAllStringSubmatch(content, -1) {
		if convertedShortcodes[m[1]] || !looksLikeShortcode(m, content) {
			continue
		}
		counts[m[1]]++
	}
	// Once a name is known to be a shortcode, its bare uses count too.
	for _, m := range reShortcode.FindAllStringSubmatch(content, -1) {
		if counts[m[1]] > 0 && !looksLikeShortcode(m, content) {
			counts[m[1]]++
		}
	}
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p.plan.Shortcodes = append(p.plan.Shortcodes, Shortcode{
			Name: name, Site: e.site.Spec.Key, Path: e.path, Uses: counts[name],
		})
	}
}

// ShortcodeSummary counts, for each unconverted shortcode, the pages that
// use it, most used first.
func (plan *Plan) ShortcodeSummary() (names []string, pages map[string]int) {
	pages = map[string]int{}
	for _, sc := range plan.Shortcodes {
		if pages[sc.Name] == 0 {
			names = append(names, sc.Name)
		}
		pages[sc.Name]++
	}
	sort.SliceStable(names, func(i, j int) bool {
		if pages[names[i]] != pages[names[j]] {
			return pages[names[i]] > pages[names[j]]
		}
		return names[i] < names[j]
	})
	return names, pages
}

// shortcodeReport renders unknown-shortcodes.tsv.
func (plan *Plan) shortcodeReport() []byte {
	var b strings.Builder

	b.WriteString("# Shortcodes valjean left as they are, by page.\n")
	b.WriteString("shortcode\tsite\tpath\tuses\n")
	for _, sc := range plan.Shortcodes {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%d\n", sc.Name, sc.Site, sc.Path, sc.Uses)
	}
	return []byte(b.String())
}

// looksLikeShortcode tells a shortcode from a word in brackets in prose,
// such as [sic] or [the cross]: it has name=value attributes, closes itself, has a closing tag, has
// a _ or - in its name, or stands alone on its line, like [toc].
func looksLikeShortcode(m []string, content string) (ok bool) {
	switch {
	case strings.Contains(m[2], "="), m[3] != "":
		ok = true
	case strings.ContainsAny(m[1], "_-"):
		ok = true
	case strings.Contains(content, "[/"+m[1]+"]"):
		ok = true
	default:
		for _, a := range reAloneOnLine.FindAllStringSubmatch(content, -1) {
			if a[1] == m[1] {
				ok = true
				break
			}
		}
	}
	return ok
}
