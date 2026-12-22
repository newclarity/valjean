package oldurls

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Entry redirects one old path, matched exactly, to its final target.
type Entry struct {
	Source string
	Target string
}

// List is a redirect list ordered by source.
type List []Entry

// Result is a new list and what was left out of it.
type Result struct {
	List List
	// Served counts old paths the build still serves.
	Served int
	// Skipped counts old paths something ahead of the list answers.
	Skipped int
	// Unlistable holds old paths a server may rewrite before matching.
	Unlistable []string
	// Nowhere holds old paths that lead to no page.
	Nowhere []string
}

// rePlain matches the paths a server's exact match is sure to see as they
// are. Percent-encoding, spaces and quotes may be normalized first.
var rePlain = regexp.MustCompile(`^/[A-Za-z0-9/._~,+-]*$`)

// reOddSegment matches empty, "." and ".." segments, also normalized away.
var reOddSegment = regexp.MustCompile(`//|/\.{1,2}(?:/|$)`)

// rePaginationStub is a page Hugo writes for page 1 of every list.
var rePaginationStub = regexp.MustCompile(`/page/1/?$`)

// reRegexChars matches any character that makes a rule more than one path.
// A dot is not one: rules write ".aspx" and mean it.
var reRegexChars = regexp.MustCompile(`[\\^$*+?()\[\]{}|]`)

// List resolves every old path into a redirect list.
func (r *Resolver) List() (res *Result) {
	var target string

	res = &Result{}
	for _, p := range r.sources() {
		switch {
		case !plain(p):
			res.Unlistable = append(res.Unlistable, p)
			continue
		case r.skips(p):
			res.Skipped++
			continue
		case r.keeps(p):
			res.Served++
			continue
		}
		target = r.Resolve(p)
		if target == "" || target == p {
			res.Nowhere = append(res.Nowhere, p)
			continue
		}
		res.List = append(res.List, Entry{Source: p, Target: target})
	}
	return res
}

// plain reports whether a list can match a path.
func plain(path string) bool {
	return rePlain.MatchString(path) && !reOddSegment.MatchString(path)
}

// keeps reports whether the build answers a path itself, so a redirect would
// hide a page.
func (r *Resolver) keeps(path string) (ok bool) {
	var rel string

	rel, ok = r.build.find(path)
	if !ok {
		goto end
	}
	_, ok = r.build.stubs[rel]
	ok = !ok || !r.replaces(path)
end:
	return ok
}

// replaces reports whether the list should answer for a redirect page in the
// build. It leaves Hugo's own page-1 redirects alone, and those between a
// term's usual and permanent pages, which turn into real pages and back as
// posts are published.
func (r *Resolver) replaces(path string) (ok bool) {
	if rePaginationStub.MatchString(path) {
		goto end
	}
	for base, permBase := range r.termPages {
		if strings.HasPrefix(path, base) || strings.HasPrefix(path, permBase) {
			goto end
		}
	}
	ok = true
end:
	return ok
}

// sources gathers every old path, sorted, with and without a trailing slash.
func (r *Resolver) sources() (paths []string) {
	var seen map[string]bool

	seen = map[string]bool{}
	for _, p := range r.oldPaths {
		addForms(seen, p)
	}
	for p := range r.exact {
		addForms(seen, p)
	}
	for _, p := range r.build.stubPaths() {
		if r.replaces(p) {
			addForms(seen, p)
		}
	}
	for _, rl := range r.rules {
		if !reRegexChars.MatchString(rl.from) {
			addForms(seen, rl.from)
			addForms(seen, strings.ToLower(rl.from))
		}
	}
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// addForms adds a path with and without its trailing slash. A path ending in
// a file name gets no slash.
func addForms(seen map[string]bool, path string) {
	var bare string

	bare = strings.TrimSuffix(path, "/")
	if bare == "" || !strings.HasPrefix(path, "/") {
		return
	}
	seen[bare] = true
	if bare != path || !strings.Contains(bare[strings.LastIndex(bare, "/"):], ".") {
		seen[bare+"/"] = true
	}
}

const listHeader = "source\ttarget"

// Encode renders the list as tab-separated text with a header row.
func (l List) Encode() []byte {
	var b strings.Builder

	b.WriteString(listHeader + "\n")
	for _, e := range l {
		fmt.Fprintf(&b, "%s\t%s\n", e.Source, e.Target)
	}
	return []byte(b.String())
}

// ParseList reads what Encode writes.
func ParseList(data []byte) (l List, err error) {
	var fields []string
	var seen map[string]bool

	seen = map[string]bool{}
	for i, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if i == 0 {
			if line != listHeader {
				err = NewErr(ErrInvalidList, "line", 1, "reason", "the header must be source and target, separated by a tab")
				goto end
			}
			continue
		}
		fields = strings.Split(line, "\t")
		if len(fields) != 2 || fields[0] == "" || fields[1] == "" {
			err = NewErr(ErrInvalidList, "line", i+1, "reason", "want an old path, a tab and a target")
			goto end
		}
		if seen[fields[0]] {
			err = NewErr(ErrInvalidList, "line", i+1, "reason", fields[0]+" is listed twice")
			goto end
		}
		seen[fields[0]] = true
		l = append(l, Entry{Source: fields[0], Target: fields[1]})
	}
end:
	return l, err
}

// Diff describes, in order of path, how the list differs from what it should be.
func (l List) Diff(want List) (diffs []string) {
	var have, wanted map[string]string
	var target string
	var ok bool
	var lines map[string]string
	var paths []string

	have, wanted, lines = l.targets(), want.targets(), map[string]string{}
	for _, e := range want {
		target, ok = have[e.Source]
		switch {
		case !ok:
			lines[e.Source] = fmt.Sprintf("missing %s -> %s", e.Source, e.Target)
		case target != e.Target:
			lines[e.Source] = fmt.Sprintf("changed %s -> %s (the list has %s)", e.Source, e.Target, target)
		}
	}
	for _, e := range l {
		_, ok = wanted[e.Source]
		if !ok {
			lines[e.Source] = fmt.Sprintf("extra %s -> %s", e.Source, e.Target)
		}
	}
	for p := range lines {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		diffs = append(diffs, lines[p])
	}
	return diffs
}

// targets maps each source to its target.
func (l List) targets() (m map[string]string) {
	m = make(map[string]string, len(l))
	for _, e := range l {
		m[e.Source] = e.Target
	}
	return m
}
