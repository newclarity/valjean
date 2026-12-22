package oldurls

import (
	"net/url"
	"strings"
)

// Request is one logged request for an old URL, and where it should land.
type Request struct {
	Path string
	// Query is the query string without its "?", which matters only for
	// WordPress shortlinks such as ?p=123.
	Query string
	Want  string
	// IDs maps WordPress post IDs to paths, for the site the request was made
	// to. IDs are unique only within one WordPress site.
	IDs map[string]string
}

// Miss is a request that does not land where it should.
type Miss struct {
	Request Request
	// Got is where the request lands, or "" when nothing answers it.
	Got string
}

// ReplayResult counts what Replay did.
type ReplayResult struct {
	Landed int
	// Skipped counts requests something ahead of the list answers.
	Skipped int
	Misses  []Miss
}

// shortlinkParams are the query parameters WordPress takes a post ID in.
var shortlinkParams = []string{"p", "page_id", "attachment_id"}

// Replay follows each request through the list and the build, as a visitor's
// browser would, and compares where it lands with where it should.
func (r *Resolver) Replay(list List, requests []Request) (res *ReplayResult) {
	var targets map[string]string
	var got, want string

	res = &ReplayResult{}
	targets = list.targets()
	for _, req := range requests {
		if r.skips(req.Path) {
			res.Skipped++
			continue
		}
		got = r.land(targets, req)
		// The expected target may itself have moved since it was written down.
		want = r.follow(targets, req.Want)
		if want == "" {
			want = r.Resolve(req.Want)
		}
		if got == "" || !sameTarget(got, want) {
			res.Misses = append(res.Misses, Miss{Request: req, Got: got})
			continue
		}
		res.Landed++
	}
	return res
}

// land returns where one request ends up.
func (r *Resolver) land(targets map[string]string, req Request) (got string) {
	var id, to string

	id = shortlinkID(req.Path, req.Query)
	if id != "" {
		to = req.IDs[id]
		if to != "" {
			got = r.follow(targets, to)
		}
		goto end
	}
	got = r.follow(targets, req.Path)
	if got == "" && !plain(req.Path) {
		// The list cannot hold this path, so only the site's own 404 page
		// can redirect it, by the same rules.
		got = r.Resolve(req.Path)
	}
end:
	return got
}

// follow applies the list and the build's own redirect pages to a path until
// it lands on a page, a file or another site. It returns "" when it lands on
// none of them.
func (r *Resolver) follow(targets map[string]string, path string) (got string) {
	var u *url.URL
	var err error
	var to, rel, fragment string
	var ok bool

	for range maxHops {
		u, err = url.Parse(path)
		if err != nil {
			goto end
		}
		if u.Host != "" {
			got = path
			goto end
		}
		if u.Fragment != "" {
			fragment = "#" + u.EscapedFragment()
		}
		to, ok = targets[u.EscapedPath()]
		if ok {
			path = to
			continue
		}
		rel, ok = r.build.find(u.EscapedPath())
		if !ok {
			goto end
		}
		to, ok = r.build.stubs[rel]
		if ok {
			path = to
			continue
		}
		got = r.stable(u.EscapedPath()) + fragment
		goto end
	}
end:
	return got
}

// IsShortlink reports whether a request is a WordPress shortlink: /?p=123.
func IsShortlink(path, query string) bool {
	return shortlinkID(path, query) != ""
}

// shortlinkID returns the post ID a home page request asks for, or "".
func shortlinkID(path, query string) (id string) {
	var q url.Values
	var err error

	if path != "/" || query == "" {
		goto end
	}
	q, err = url.ParseQuery(query)
	if err != nil {
		goto end
	}
	for _, param := range shortlinkParams {
		id = q.Get(param)
		if id != "" {
			break
		}
	}
end:
	return id
}

// sameTarget compares two targets, ignoring a trailing slash, which a static
// host adds, and a #fragment only one of them has.
func sameTarget(got, want string) bool {
	var gotPath, gotFrag, wantPath, wantFrag string

	gotPath, gotFrag, _ = strings.Cut(got, "#")
	wantPath, wantFrag, _ = strings.Cut(want, "#")
	return strings.TrimSuffix(unescape(gotPath), "/") == strings.TrimSuffix(unescape(wantPath), "/") &&
		(gotFrag == wantFrag || gotFrag == "" || wantFrag == "")
}
