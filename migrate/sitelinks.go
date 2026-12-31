package migrate

import (
	"html"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// siteHome is one address a WordPress site was served at.
type siteHome struct {
	site *SitePlan
	// host is lowercase and lacks www.
	host string
	// folder is the path of a WordPress kept in a subfolder, such as /blog,
	// or "". Its Hugo site has the same pages without the folder.
	folder string
	// origin is what a path outside the folder needs to be a full URL.
	origin string
}

// reURLHost finds a URL's host, without its port.
var reURLHost = regexp.MustCompile(`(?i)^(?:https?:)?//([^/:?#]+)`)

func bareHost(host string) string {
	return strings.TrimPrefix(strings.ToLower(host), "www.")
}

// siteHomes lists the addresses of each site: its home URL, then its other
// domains, where it is taken to have been at the root.
func siteHomes(sites []*SitePlan) (homes []siteHome) {
	for _, sp := range sites {
		var own string

		u, err := url.Parse(sp.Source.Site.Options[wpsrc.HomeOption])
		if err == nil && u.Host != "" {
			own = bareHost(u.Hostname())
			homes = append(homes, siteHome{
				site: sp, host: own, folder: strings.TrimRight(u.Path, "/"), origin: u.Scheme + "://" + u.Host,
			})
			// A development copy's folder is not the live site's: a path
			// outside it was written for the live site, at its root.
			if isDevHost(u) && strings.Trim(u.Path, "/") != "" {
				homes = append(homes, siteHome{site: sp, host: own})
			}
		}
		for _, d := range sp.Spec.Domains {
			if bareHost(d) != own {
				homes = append(homes, siteHome{site: sp, host: bareHost(d)})
			}
		}
	}
	return homes
}

// devSuffixes end the host names that only work on a private network.
var devSuffixes = []string{".localhost", ".local", ".test", ".lan", ".home", ".internal"}

// oldDevSuffixes were popular for development copies before they became public
// domains. Browsers open .dev only over https, and a live .box site has it too,
// so a home URL with plain http is a development copy's.
var oldDevSuffixes = []string{".dev", ".box"}

// isDevHost reports whether a home URL is that of a development copy.
func isDevHost(u *url.URL) (dev bool) {
	var host string

	host = strings.ToLower(u.Hostname())
	dev = u.Port() != "" || !strings.Contains(host, ".") || net.ParseIP(host) != nil
	for _, suffix := range devSuffixes {
		dev = dev || strings.HasSuffix(host, suffix)
	}
	for _, suffix := range oldDevSuffixes {
		dev = dev || u.Scheme == "http" && strings.HasSuffix(host, suffix)
	}
	return dev
}

// inFolder returns path as it is within the site, and whether it is there.
func (h *siteHome) inFolder(path string) (rel string, ok bool) {
	var n int

	n = len(h.folder)
	switch {
	case n == 0:
		rel, ok = path, true
	case len(path) < n || !strings.EqualFold(path[:n], h.folder):
	case len(path) == n:
		rel, ok = "/", true
	case path[n] == '/':
		rel, ok = path[n:], true
	}
	return rel, ok
}

// ownerOf finds which site answered a path at a host. With one site in a
// subfolder of another, the longer folder wins. The result is nil when the
// path belongs to something else on the host.
func (p *planner) ownerOf(host, path string) (owner *siteHome) {
	for i := range p.homes {
		h := &p.homes[i]
		if h.host != host {
			continue
		}
		_, ok := h.inFolder(path)
		if ok && (owner == nil || len(h.folder) > len(owner.folder)) {
			owner = h
		}
	}
	return owner
}

// homeOf is a site's own address, or nil when it names none.
func (p *planner) homeOf(sp *SitePlan) (home *siteHome) {
	for i := range p.homes {
		if p.homes[i].site == sp && p.homes[i].origin != "" {
			home = &p.homes[i]
			break
		}
	}
	return home
}

// isSiteRoot reports whether a URL is a site's home page.
func (p *planner) isSiteRoot(u string) (root bool) {
	var path, rel string
	var owner *siteHome

	path = p.hosts.localPath(u)
	if path == "" {
		goto end
	}
	owner = p.ownerOf(urlHost(u), path)
	if owner == nil {
		goto end
	}
	rel, _ = owner.inFolder(path)
	root = rel == "/"
end:
	return root
}

func urlHost(u string) (host string) {
	var m []string

	m = reURLHost.FindStringSubmatch(strings.TrimSpace(u))
	if m != nil {
		host = bareHost(m[1])
	}
	return host
}

// rewriter returns the link rewriter for a site's content: links to any of
// the sites become site-relative, links to moved items point at their new
// paths, and a link beside a WordPress in a subfolder stays a full URL. With
// a nil site, a link that is only a path is taken to be one of the new site.
func (p *planner) rewriter(sp *SitePlan) func(string) string {
	return func(u string) (out string) {
		var path, base, suffix, rel, mapped string
		var owner, home *siteHome
		var ok bool

		out = u
		path = p.hosts.localPath(unwrapPhoton(u))
		if path != "" {
			base, suffix = splitSuffix(path)
			owner = p.ownerOf(urlHost(unwrapPhoton(u)), base)
		}
		if path == "" {
			if !strings.HasPrefix(u, "/") || strings.HasPrefix(u, "//") {
				goto end
			}
			base, suffix = splitSuffix(u)
			home = p.homeOf(sp)
			if home != nil {
				owner = p.ownerOf(home.host, base)
			}
			// Several development copies can share a host; the path is
			// this site's own.
			if owner != nil && owner.origin == "" && owner.site != sp {
				owner = &siteHome{site: sp, host: home.host}
			}
		}
		rel = base
		if owner != nil {
			rel, _ = owner.inFolder(base)
		}
		if isMediaPath(base) {
			// Resizing queries such as ?resize=300,200 mean nothing to a
			// static host; keep only a #fragment. Files stay where they were.
			suffix = fragmentOf(suffix)
			rel = base
		}
		if owner == nil && len(p.homes) > 0 && !isMediaPath(base) {
			switch {
			case path != "":
				goto end
			case home != nil:
				out = home.origin + u
				goto end
			}
		}
		if owner != nil && rel == "/" {
			mapped, ok = p.shortlinkTarget(owner.site, suffix)
			if ok {
				out = mapped + fragmentOf(suffix)
				goto end
			}
			if base != rel {
				out = rel + suffix
				goto end
			}
		}
		// A WXR export records full paths, so its pages keep the folder.
		for _, try := range []string{base, rel} {
			mapped, ok = p.linkMap[pathKey(try)]
			if !ok {
				mapped, ok = p.ruleTarget(try)
			}
			if ok {
				out = mapped + suffix
				goto end
			}
			_, ok = p.byPath[pathKey(try)]
			if ok {
				out = try + suffix
				goto end
			}
		}
		out = rel + suffix
	end:
		return out
	}
}

// shortlinkTarget is the new path of the post a home page link such as
// /?p=123 names, when it was converted.
func (p *planner) shortlinkTarget(sp *SitePlan, suffix string) (to string, ok bool) {
	var query url.Values
	var text string
	var err error

	text, _, _ = strings.Cut(strings.TrimPrefix(html.UnescapeString(suffix), "?"), "#")
	query, err = url.ParseQuery(text)
	if err != nil {
		goto end
	}
	for _, param := range shortlinkParams {
		if query.Get(param) == "" {
			continue
		}
		to, ok = p.plan.Redirects.IDs[sp.Spec.Key][query.Get(param)]
		if ok {
			break
		}
	}
end:
	return to, ok
}
