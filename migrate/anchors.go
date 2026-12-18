package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

// Old posts used hand-made in-page anchors: footnote markers like
// <a href="#note-1">[1]</a> pointing at <li id="note-1">, tables of
// contents pointing at <h3 id="...">, and <a name="..."> targets. The
// Markdown converter drops id and name attributes, so those links would go
// nowhere. keepAnchors re-adds every old id as an empty <a id> (so links from
// elsewhere keep working too), and gives footnotes a link back to their marker.

var (
	reIDElem  = regexp.MustCompile(`(?is)<(\w+)\b([^>]*?)\s(id|name)\s*=\s*["']([^"']+)["']([^>]*)>`)
	reHrefAtt = regexp.MustCompile(`(?i)\shref\s*=`)
	reHashRef = regexp.MustCompile(`(?is)<a\b[^>]*?\shref\s*=\s*["']#([^"']+)["'][^>]*>`)
	reANCTok  = regexp.MustCompile(`XXAN(\d{4})XX`)
)

// noAnchor lists elements whose ids are not link targets (embeds, form fields).
var noAnchor = map[string]bool{
	"param": true, "script": true, "style": true, "input": true, "meta": true,
	"embed": true, "object": true, "iframe": true, "source": true, "select": true,
	"textarea": true, "button": true, "form": true,
}

// inlineTarget lists elements whose content can take an inline anchor at its start.
var inlineTarget = map[string]bool{
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"li": true, "p": true, "a": true, "span": true, "em": true, "strong": true,
	"b": true, "i": true, "dt": true, "dd": true, "td": true, "th": true,
}

func (c *converter) anchorTok(rawHTML string) string {
	c.anchors = append(c.anchors, rawHTML)
	return fmt.Sprintf("XXAN%04dXX", len(c.anchors)-1)
}

func (c *converter) keepAnchors(h string) string {
	var refCount map[string]int
	var isNote, seen map[string]bool

	// Footnotes: list items that some marker in this post links to, with
	// exactly one such marker (so the way back is unambiguous).
	refCount = map[string]int{}
	for _, m := range reHashRef.FindAllStringSubmatch(h, -1) {
		refCount[m[1]]++
	}
	isNote = map[string]bool{}
	for _, m := range reIDElem.FindAllStringSubmatch(h, -1) {
		if strings.EqualFold(m[1], "li") && refCount[m[4]] == 1 {
			isNote[m[4]] = true
		}
	}
	seen = map[string]bool{}
	h = reIDElem.ReplaceAllStringFunc(h, func(m string) string {
		return c.anchorFor(m, seen, isNote)
	})
	for _, id := range c.notes {
		h = c.linkNoteBack(h, id)
	}
	return h
}

// anchorFor adds an empty <a id> next to one element that carries an id.
func (c *converter) anchorFor(m string, seen, isNote map[string]bool) (out string) {
	var sm []string
	var tag, attr, id, a string

	out = m
	sm = reIDElem.FindStringSubmatch(m)
	tag, attr, id = strings.ToLower(sm[1]), strings.ToLower(sm[3]), strings.TrimSpace(sm[4])
	if id == "" || seen[id] || strings.ContainsAny(id, `<>"' `) || noAnchor[tag] || (attr == "name" && tag != "a") {
		goto end
	}
	seen[id] = true
	a = c.anchorTok(`<a id="` + id + `"></a>`)
	switch {
	case tag == "a" && !reHrefAtt.MatchString(sm[2]+sm[5]):
		// <a name="x">text</a>: the converter keeps only the text.
		out = m + a
	case inlineTarget[tag] && tag != "a":
		if isNote[id] {
			c.notes = append(c.notes, id)
		}
		out = m + a
	default:
		out = a + m
	}
end:
	return out
}

// linkNoteBack gives a note's marker an id, and the note a link back to it.
func (c *converter) linkNoteBack(h, id string) string {
	var back, mark string
	var reRef, reLi *regexp.Regexp
	var loc []int

	back = c.anchorTok(` <a href="#` + id + `-ref" class="fn-back" title="Back to the text" aria-label="Back to the text">↩&#xFE0E;</a>`)
	mark = c.anchorTok(`<a id="` + id + `-ref"></a>`)
	reRef = regexp.MustCompile(`(?is)<a\b[^>]*?\shref\s*=\s*["']#` + regexp.QuoteMeta(id) + `["']`)
	loc = reRef.FindStringIndex(h)
	if loc != nil {
		h = h[:loc[0]] + mark + h[loc[0]:]
	}
	reLi = regexp.MustCompile(`(?is)(<li\b[^>]*?\s(?:id|name)\s*=\s*["']` + regexp.QuoteMeta(id) + `["'][^>]*>.*?)(</li>|<li\b|</ol>|</ul>)`)
	loc = reLi.FindStringSubmatchIndex(h)
	if loc != nil {
		h = h[:loc[3]] + back + h[loc[3]:]
	}
	return h
}

func (c *converter) restoreAnchors(s string) string {
	return reANCTok.ReplaceAllStringFunc(s, func(m string) string {
		return c.anchors[tokenIndex(m[4:8])]
	})
}
