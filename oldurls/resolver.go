package oldurls

import (
	"net/url"
	"regexp"
	"strings"
)

// Rule is a regular-expression redirect, anchored at the start of the path
// and ignoring case. To may use $1 to $9.
type Rule struct {
	From string
	To   string
}

// Args is what New needs.
type Args struct {
	Build *Build
	// Exact maps old paths to targets, ignoring case.
	Exact map[string]string
	// Rules are tried in order after Exact.
	Rules []Rule
	// Skip lists regular expressions, ignoring case, for the paths something
	// ahead of the list already answers, such as a firewall rule.
	Skip []string
	// TermPages maps a Hugo taxonomy to the path its terms have a second,
	// permanent page under: tags → /archive/tags/. Old URLs go there when
	// that page exists.
	TermPages map[string]string
	// OldPaths lists the site's old URL paths in their original case.
	OldPaths []string
}

// Resolver finds where old URLs go.
type Resolver struct {
	build     *Build
	exact     map[string]string
	rules     []rule
	skip      []*regexp.Regexp
	termPages map[string]string
	oldPaths  []string
}

type rule struct {
	from string
	re   *regexp.Regexp
	to   string
}

// New compiles a Resolver.
func New(args Args) (r *Resolver, err error) {
	var errs []error
	var re *regexp.Regexp

	r = &Resolver{
		build:     args.Build,
		exact:     map[string]string{},
		termPages: map[string]string{},
		oldPaths:  args.OldPaths,
	}
	for from, to := range args.Exact {
		r.exact[strings.ToLower(from)] = to
	}
	for _, rl := range args.Rules {
		re, err = regexp.Compile(`(?i)^(?:` + rl.From + `)`)
		if err != nil {
			errs = append(errs, NewErr(ErrInvalidRule, "from", rl.From, err))
			continue
		}
		r.rules = append(r.rules, rule{from: rl.From, re: re, to: rl.To})
	}
	for _, s := range args.Skip {
		re, err = regexp.Compile(`(?i)` + s)
		if err != nil {
			errs = append(errs, NewErr(ErrInvalidSkipPattern, "skip", s, err))
			continue
		}
		r.skip = append(r.skip, re)
	}
	for tax, base := range args.TermPages {
		r.termPages["/"+strings.Trim(tax, "/")+"/"] = "/" + strings.Trim(base, "/") + "/"
	}
	err = CombineErrs(errs)
	return r, err
}

// maxHops bounds a chain of redirects, which also ends a loop.
const maxHops = 10

// Resolve follows an old path to the page or file it ends on, or to another
// site. It returns "" for a path the build serves itself and for one that
// leads nowhere.
func (r *Resolver) Resolve(old string) (target string) {
	var u *url.URL
	var err error
	var rel, next string
	var served, stub bool

	next = old
	for hop := range maxHops {
		u, err = url.Parse(next)
		if err != nil {
			goto end
		}
		if u.Host != "" {
			target = next
			goto end
		}
		rel, served = r.build.find(u.EscapedPath())
		if !served {
			next = r.next(u.EscapedPath())
			if next == "" {
				goto end
			}
			continue
		}
		next, stub = r.build.stubs[rel]
		if stub {
			continue
		}
		if hop == 0 || u.Path == "" {
			goto end
		}
		target = r.stable(u.EscapedPath())
		if u.Fragment != "" {
			target += "#" + u.EscapedFragment()
		}
		goto end
	}
end:
	return target
}

var (
	// reSuffix matches what WordPress adds to a page's URL for its other views.
	reSuffix = regexp.MustCompile(`/(?:(?:feed|rss2?|atom|rdf|amp|embed|trackback)(?:/.*)?|comment-page-\d+/?|page/\d+/?|attachment/[^/]+/?)$`)
	reFeed   = regexp.MustCompile(`/(?:feed|rss2?|atom|rdf)/?$`)
	reDate   = regexp.MustCompile(`^/\d{4}(?:/\d{2}){0,2}/?$`)
	reYear   = regexp.MustCompile(`^\d{4}$`)
	reRef    = regexp.MustCompile(`\$\d`)
	reSlash  = regexp.MustCompile(`/{2,}`)
)

// siteFeed is the RSS feed Hugo writes for the whole site.
const siteFeed = "/index.xml"

// next returns where a path the build does not serve goes, one step along,
// or "". What the site's owner wrote down comes first, then the same page
// under another spelling, then the owner's rules, then guesses.
func (r *Resolver) next(path string) (to string) {
	var lower, stripped, parent string

	lower = strings.ToLower(unescape(path))
	stripped = reSuffix.ReplaceAllString(lower, "/")
	if stripped == "/comments/" {
		stripped = "/"
	}
	to = r.known(lower, path)
	if to != "" {
		goto end
	}
	if stripped != lower && stripped != "/" {
		to = r.known(stripped, path)
		if to != "" {
			goto end
		}
	}
	// An attachment page is below its post: /2020/hello/photo/.
	parent = parentPath(lower)
	if isPost(parent) {
		to = r.known(parent, path)
		if to != "" {
			goto end
		}
	}
	to = r.applyRules(path)
	if to != "" {
		goto end
	}
	if stripped != lower {
		to = r.nextStripped(lower, stripped)
		goto end
	}
	to = r.guess(lower)
end:
	return to
}

// nextStripped resolves another view of a page that is not in the build: the
// site's feed for a site-wide one, else wherever the page itself goes.
func (r *Resolver) nextStripped(lower, stripped string) (to string) {
	switch {
	case stripped != "/":
		to = r.next(stripped)
	case reFeed.MatchString(lower) && r.build.serves(siteFeed):
		to = siteFeed
	default:
		to = stripped
	}
	return to
}

// known returns the exact redirect for a lowercase path, or the page at it
// when only case or the slug's punctuation differs. It never returns self.
func (r *Resolver) known(lower, self string) (to string) {
	for _, k := range []string{lower, withSlash(lower), strings.TrimSuffix(lower, "/")} {
		to = r.exact[k]
		if to != "" && to != self {
			goto end
		}
	}
	to = r.build.page(lower)
	if to != "" {
		goto end
	}
	to = r.build.postLike(lower)
end:
	return to
}

// applyRules returns where the first matching rule sends a path.
func (r *Resolver) applyRules(path string) (to string) {
	var m []string

	for _, rl := range r.rules {
		m = rl.re.FindStringSubmatch(path)
		if m == nil {
			continue
		}
		to = reRef.ReplaceAllStringFunc(rl.to, func(ref string) (v string) {
			var n int

			n = int(ref[1] - '0')
			if n < len(m) {
				v = m[n]
			}
			return v
		})
		if !strings.Contains(to, "://") {
			to = reSlash.ReplaceAllString(to, "/")
		}
		if to != path {
			break
		}
		to = ""
	}
	return to
}

// guess finds the post an unknown path means, the way WordPress does: by its
// slug without the date, or by the start of its slug. A date archive goes to
// the nearest longer period that has one.
func (r *Resolver) guess(lower string) (to string) {
	var segs []string
	var last string

	if reDate.MatchString(lower) {
		for lower = parentPath(lower); lower != "/" && to == ""; lower = parentPath(lower) {
			to = r.build.page(lower)
		}
		goto end
	}
	segs = strings.Split(strings.Trim(lower, "/"), "/")
	last = segs[len(segs)-1]
	if len(segs) == 1 {
		if len(last) < 4 {
			goto end
		}
		to = r.build.postBySlug(last)
		if to == "" {
			to = r.build.postByPrefix(last)
		}
		goto end
	}
	// A relative link in an old post resolved against the post's own URL:
	// /post-a/post-b/ means post-b, and /post-a/junk means post-a.
	to = r.build.postBySlug(last)
	if to == "" && !reYear.MatchString(segs[0]) {
		to = r.build.postBySlug(segs[0])
	}
end:
	return to
}

// stable returns the permanent page of a term when it has one, else path.
// The usual term page can come and go as posts are published.
func (r *Resolver) stable(path string) (out string) {
	var perm string

	out = path
	for base, permBase := range r.termPages {
		if !strings.HasPrefix(path, base) || path == base {
			continue
		}
		perm = permBase + strings.TrimPrefix(path, base)
		if r.build.serves(perm) {
			out = perm
		}
		break
	}
	return out
}

// skips reports whether something ahead of the list answers a path.
func (r *Resolver) skips(path string) (ok bool) {
	for _, re := range r.skip {
		ok = re.MatchString(path)
		if ok {
			break
		}
	}
	return ok
}

// parentPath drops a path's last segment.
func parentPath(path string) string {
	path = strings.TrimSuffix(path, "/")
	return path[:strings.LastIndex(path, "/")+1]
}

func isPost(path string) (ok bool) {
	_, ok = parsePost(path)
	return ok
}
