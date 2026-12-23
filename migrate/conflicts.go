package migrate

import (
	"html"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// URLConflict is one post that had the same WordPress URL as another post
// of its site, and what the plan did about it.
type URLConflict struct {
	Site string
	ID   int
	Type string
	// WPPath is the URL path both posts had.
	WPPath string
	Title  string
	// Path is where the plan put the post; empty when it was skipped.
	Path string
	// Skipped is set for an exact copy of the post that kept the path.
	Skipped bool
	// Moved is set for a post given a new path.
	Moved bool
	// Why says what the plan did, in words.
	Why string
}

// canSettle reports whether a clash of two posts over one path is settled
// automatically: both are from one site, where WordPress showed only one of
// them, and no item in the site file chose either path.
func canSettle(prev, e *planned) (ok bool) {
	ok = prev.site == e.site && !hasItemURL(prev) && !hasItemURL(e)
	return ok
}

func hasItemURL(e *planned) (has bool) {
	has = e.item != nil && e.item.URL != ""
	return has
}

// settleConflict decides which of two posts of one site with the same path
// keeps it, the way WordPress chose which one to show, and gives the other
// a free path ending in -2, -3 and so on. Of two exact copies, the lower ID
// keeps the path and the other is skipped. It reports whether e is still to
// be planned.
func (p *planner) settleConflict(prev, e *planned) (planE bool) {
	var winner, loser *planned
	var copies bool

	copies = sameContent(prev.post, e.post)
	winner, loser = prev, e
	switch {
	case copies && e.post.ID < prev.post.ID:
		winner, loser = e, prev
	case !copies && outranks(e.post, prev.post):
		winner, loser = e, prev
	}
	if copies {
		p.skipCopy(winner, loser)
	}
	if !copies {
		p.moveLoser(winner, loser)
	}
	p.recordWinner(winner, loser)
	planE = !copies || loser != e
	return planE
}

// outranks reports whether WordPress showed a over b at the same URL: a page
// over any other type, else the newer post, as WordPress's query for a slug
// orders by date, newest first.
func outranks(a, b *wpsrc.Post) (ok bool) {
	switch {
	case a.Type == wpsrc.PageType && b.Type != wpsrc.PageType:
		ok = true
	case a.Type != wpsrc.PageType && b.Type == wpsrc.PageType:
	case a.Date != b.Date:
		ok = a.Date > b.Date
	default:
		ok = a.ID > b.ID
	}
	return ok
}

func keptBecause(winner, loser *wpsrc.Post) (why string) {
	switch {
	case sameContent(winner, loser):
		why = "it is the original of an exact copy"
	case winner.Type == wpsrc.PageType && loser.Type != wpsrc.PageType:
		why = "WordPress showed the page, not the " + loser.Type
	default:
		why = "WordPress showed the newest post with this URL"
	}
	return why
}

// sameContent reports whether two posts are exact copies, as a repeated
// import leaves them.
func sameContent(a, b *wpsrc.Post) (same bool) {
	same = a.Type == b.Type && a.Title == b.Title && a.Content == b.Content
	return same
}

// skipCopy drops an exact copy; its old ?p= link leads to the original.
func (p *planner) skipCopy(winner, dup *planned) {
	var key string

	key = dup.site.Spec.Key
	dup.site.Skipped++
	p.removeEntry(dup)
	p.plan.Redirects.IDs[key][strconv.Itoa(dup.post.ID)] = winner.path
	p.plan.URLConflicts = append(p.plan.URLConflicts, URLConflict{
		Site:    key,
		ID:      dup.post.ID,
		Type:    dup.post.Type,
		WPPath:  dup.wpPath,
		Title:   html.UnescapeString(dup.post.Title),
		Skipped: true,
		Why:     "skipped: an exact copy of " + dup.post.Type + " " + strconv.Itoa(winner.post.ID),
	})
}

// moveLoser gives the post that lost the path the first free one with a
// number added. Its old URL showed the winner, so it gets no alias for it.
// A post already planned is moved; one being planned is marked.
func (p *planner) moveLoser(winner, loser *planned) {
	var key, oldPath string
	var planned bool

	key = loser.site.Spec.Key
	oldPath = loser.path
	planned = p.byPath[pathKey(oldPath)] == loser
	loser.path = p.freePath(oldPath)
	loser.lost = true
	loser.alias = withoutPath(loser.alias, loser.wpPath)
	if planned {
		delete(p.byPath, pathKey(oldPath))
		p.byPath[pathKey(loser.path)] = loser
		p.plan.Redirects.IDs[key][strconv.Itoa(loser.post.ID)] = loser.path
		delete(p.linkMap, pathKey(loser.wpPath))
		for _, a := range loser.alias {
			p.linkMap[pathKey(a)] = loser.path
		}
	}
	p.plan.URLConflicts = append(p.plan.URLConflicts, URLConflict{
		Site:   key,
		ID:     loser.post.ID,
		Type:   loser.post.Type,
		WPPath: loser.wpPath,
		Title:  html.UnescapeString(loser.post.Title),
		Path:   loser.path,
		Moved:  true,
		Why:    "moved: " + keptBecause(winner.post, loser.post),
	})
}

// recordWinner notes the post that kept the path, once.
func (p *planner) recordWinner(winner, loser *planned) {
	for _, c := range p.plan.URLConflicts {
		if c.Site == winner.site.Spec.Key && c.ID == winner.post.ID {
			return
		}
	}
	p.plan.URLConflicts = append(p.plan.URLConflicts, URLConflict{
		Site:   winner.site.Spec.Key,
		ID:     winner.post.ID,
		Type:   winner.post.Type,
		WPPath: winner.wpPath,
		Title:  html.UnescapeString(winner.post.Title),
		Path:   winner.path,
		Why:    "kept the URL: " + keptBecause(winner.post, loser.post),
	})
}

// freePath is path with -2, -3 and so on added to its last segment, the
// first that no post has.
func (p *planner) freePath(path string) (free string) {
	var base string
	var taken bool

	base = strings.TrimSuffix(path, "/")
	for n := 2; ; n++ {
		free = base + "-" + strconv.Itoa(n) + "/"
		_, taken = p.byPath[pathKey(free)]
		if !taken {
			break
		}
	}
	return free
}

// removeEntry takes a planned post out of the plan's entries and paths.
func (p *planner) removeEntry(e *planned) {
	for i, x := range p.entries {
		if x == e {
			p.entries = append(p.entries[:i], p.entries[i+1:]...)
			break
		}
	}
	if p.byPath[pathKey(e.path)] == e {
		delete(p.byPath, pathKey(e.path))
	}
}

func withoutPath(paths []string, drop string) (out []string) {
	for _, s := range paths {
		if pathKey(s) == pathKey(drop) {
			continue
		}
		out = append(out, s)
	}
	return out
}
