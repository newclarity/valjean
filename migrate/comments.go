package migrate

import (
	"html"
	"regexp"
	"sort"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// Comment is one approved legacy comment as comments.json stores it. Author
// emails and IP addresses are never written.
type Comment struct {
	ID     int    `json:"id"`
	Parent int    `json:"parent,omitempty"`
	Author string `json:"author"`
	URL    string `json:"url,omitempty"`
	Date   string `json:"date"`
	// Depth is how deep a reply is nested: 0 for a comment on the post.
	Depth int `json:"depth,omitempty"`
	// Kind is pingback or trackback; empty for ordinary comments.
	Kind string `json:"kind,omitempty"`
	HTML string `json:"html"`
}

var allowedTags = map[string]bool{
	"a": true, "p": true, "br": true, "em": true, "strong": true, "i": true,
	"b": true, "code": true, "pre": true, "blockquote": true, "ul": true,
	"ol": true, "li": true, "q": true, "s": true, "del": true, "strike": true,
	"cite": true, "abbr": true, "acronym": true, "sub": true, "sup": true,
}

var (
	reTag  = regexp.MustCompile(`(?s)<(/?)([a-zA-Z][a-zA-Z0-9]*)([^>]*)>`)
	reHref = regexp.MustCompile(`(?i)\bhref\s*=\s*["']([^"']*)["']`)
)

// comments returns a post's approved comments in reading order: oldest
// first, each reply right after the comment it answers.
func comments(post *wpsrc.Post, rewrite func(string) string) (out []Comment) {
	var kind, u string

	for _, c := range post.Comments {
		if c.Approved != "1" {
			continue
		}
		kind = c.Type
		if kind == "comment" {
			kind = ""
		}
		u = strings.TrimSpace(c.AuthorURL)
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			u = ""
		}
		out = append(out, Comment{
			ID:     c.ID,
			Parent: c.Parent,
			Author: strings.TrimSpace(decodeEntities(c.Author)),
			URL:    rewrite(u),
			Date:   wpTime(c.DateGMT, ""),
			Kind:   kind,
			HTML:   sanitizeComment(autop(rewriteAttrs(c.Content, rewrite))),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Date < out[j].Date || out[i].Date == out[j].Date && out[i].ID < out[j].ID
	})
	return threaded(out)
}

// threaded orders comments, already oldest first, so each reply follows
// its parent, and sets their depth. A reply whose parent was not approved
// starts a thread of its own.
func threaded(in []Comment) (out []Comment) {
	var replies map[int][]int
	var present, done map[int]bool
	var parent int
	var add func(i, depth int)

	present = map[int]bool{}
	for _, c := range in {
		present[c.ID] = true
	}
	replies = map[int][]int{}
	for i, c := range in {
		parent = c.Parent
		if !present[parent] || parent == c.ID {
			parent = 0
		}
		replies[parent] = append(replies[parent], i)
	}
	done = map[int]bool{}
	add = func(i, depth int) {
		if done[i] {
			return
		}
		done[i] = true
		c := in[i]
		c.Depth = depth
		out = append(out, c)
		for _, r := range replies[c.ID] {
			add(r, depth+1)
		}
	}
	for _, i := range replies[0] {
		add(i, 0)
	}
	// Replies caught in a loop of parents reach no thread; keep them anyway.
	for i := range in {
		add(i, 0)
	}
	return out
}

// rewriteAttrs rewrites every href and src in an HTML fragment.
func rewriteAttrs(h string, rewrite func(string) string) string {
	return reAttrURL.ReplaceAllStringFunc(h, func(m string) string {
		var sm []string

		sm = reAttrURL.FindStringSubmatch(m)
		return sm[1] + sm[2] + rewrite(sm[3]) + sm[4]
	})
}

// sanitizeComment keeps a small allowlist of tags; links get rel="nofollow ugc".
func sanitizeComment(h string) string {
	return reTag.ReplaceAllStringFunc(h, sanitizeTag)
}

func sanitizeTag(m string) (out string) {
	var sm, hm []string
	var name, href, lh string

	sm = reTag.FindStringSubmatch(m)
	name = strings.ToLower(sm[2])
	switch {
	case !allowedTags[name]:
		out = ""
	case sm[1] == "/":
		out = "</" + name + ">"
	case name == "br":
		out = "<br>"
	case name != "a":
		out = "<" + name + ">"
	default:
		hm = reHref.FindStringSubmatch(sm[3])
		if hm != nil {
			href = strings.TrimSpace(hm[1])
		}
		lh = strings.ToLower(href)
		if !strings.HasPrefix(lh, "http://") && !strings.HasPrefix(lh, "https://") && !strings.HasPrefix(lh, "/") {
			out = "<a>"
			break
		}
		out = `<a href="` + html.EscapeString(html.UnescapeString(href)) + `" rel="nofollow ugc">`
	}
	return out
}
