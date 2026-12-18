package migrate

import (
	"bytes"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

// StarterArgs is what Starters needs.
type StarterArgs struct {
	// Sources are WXR exports and database dumps, in any order. Files for
	// the same site (by its home URL) become one site file.
	Sources []dt.Filepath
	// OutDir is where the site files will be written; their source paths
	// are made relative to it.
	OutDir      dt.DirPath
	TablePrefix string
}

// StarterFile is one site file to write.
type StarterFile struct {
	Filepath dt.Filepath
	Key      string
	Domain   string
	WXR      dt.Filepath
	Dump     dt.Filepath
	Text     string
	Posts    int
	Pages    int
}

// Starters loads each source and drafts one site file per WordPress site.
func Starters(args StarterArgs) (files []*StarterFile, err error) {
	var byDomain map[string]*StarterFile
	var sf *StarterFile
	var domain string
	var isDump bool
	var site *wpsrc.Site
	var domains []string

	byDomain = map[string]*StarterFile{}
	for _, src := range args.Sources {
		isDump, err = isDumpFile(src)
		if err != nil {
			goto end
		}
		site, err = loadOne(src, isDump, args.TablePrefix)
		if err != nil {
			goto end
		}
		domain = siteHost(site)
		if domain == "" {
			err = NewErr(ErrNoHomeURL, src.ErrKV())
			goto end
		}
		sf = byDomain[domain]
		if sf == nil {
			sf = &StarterFile{Domain: domain}
			byDomain[domain] = sf
			domains = append(domains, domain)
		}
		err = sf.setSource(src, isDump)
		if err != nil {
			goto end
		}
	}
	sort.Strings(domains)
	for _, domain = range domains {
		sf = byDomain[domain]
		err = sf.draft(args)
		if err != nil {
			goto end
		}
		files = append(files, sf)
	}
end:
	return files, err
}

func (sf *StarterFile) setSource(src dt.Filepath, isDump bool) (err error) {
	switch {
	case isDump && sf.Dump != "":
		err = NewErr(ErrTwoSourcesOneSite, "domain", sf.Domain, "first", string(sf.Dump), "second", string(src))
	case isDump:
		sf.Dump = src
	case sf.WXR != "":
		err = NewErr(ErrTwoSourcesOneSite, "domain", sf.Domain, "first", string(sf.WXR), "second", string(src))
	default:
		sf.WXR = src
	}
	return err
}

// draft loads the site from all its sources and writes the site file text.
func (sf *StarterFile) draft(args StarterArgs) (err error) {
	var result *wpsrc.LoadResult
	var sa sitespec.StarterArgs

	result, err = wpsrc.Load(wpsrc.LoadArgs{WXR: sf.WXR, Dump: sf.Dump, TablePrefix: args.TablePrefix})
	if err != nil {
		goto end
	}
	sf.Key = strings.ReplaceAll(strings.TrimPrefix(sf.Domain, "www."), ".", "-")
	sf.Filepath = dt.FilepathJoin(args.OutDir, strings.TrimPrefix(sf.Domain, "www.")+".yaml")
	sa = sitespec.StarterArgs{
		Key:         sf.Key,
		Domains:     siteHosts(result.Site),
		WXR:         relTo(args.OutDir, sf.WXR),
		Dump:        relTo(args.OutDir, sf.Dump),
		TablePrefix: result.TablePrefix,
		Terms:       map[string]map[string]int{},
		TermNames:   result.Site.TermNames,
	}
	for _, post := range result.Site.Posts {
		sf.count(post, &sa)
	}
	sf.Text = sitespec.Starter(sa)
end:
	return err
}

// count adds one post to the starter's term counts and statistics.
func (sf *StarterFile) count(post *wpsrc.Post, sa *sitespec.StarterArgs) {
	if post.Status != wpsrc.PublishStatus {
		return
	}
	switch post.Type {
	case wpsrc.PostType:
		sf.Posts++
		if redash(slugPath(post), post.Title) != "" {
			sa.UndashedCount++
		}
	case wpsrc.PageType:
		sf.Pages++
	default:
		return
	}
	for _, t := range post.Terms {
		if internalTaxonomies[t.Taxonomy] {
			continue
		}
		if sa.Terms[t.Taxonomy] == nil {
			sa.Terms[t.Taxonomy] = map[string]int{}
		}
		sa.Terms[t.Taxonomy][t.Slug]++
	}
}

// slugPath is enough of a path for redash to test the slug.
func slugPath(post *wpsrc.Post) string {
	return "/x/" + post.Name + "/"
}

func loadOne(src dt.Filepath, isDump bool, prefix string) (site *wpsrc.Site, err error) {
	if isDump {
		site, _, err = wpsrc.LoadDump(wpsrc.LoadDumpArgs{Filepath: src, TablePrefix: prefix})
		goto end
	}
	site, err = wpsrc.LoadWXR(src)
end:
	return site, err
}

// isDumpFile tells a SQL dump from a WXR export by extension, else by content.
func isDumpFile(src dt.Filepath) (isDump bool, err error) {
	var data []byte
	var head []byte

	switch strings.ToLower(string(src.Ext())) {
	case ".sql":
		isDump = true
		goto end
	case ".xml", ".wxr":
		goto end
	}
	data, err = src.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingSource, src.ErrKV(), err)
		goto end
	}
	head = data[:min(len(data), 512)]
	isDump = !bytes.HasPrefix(bytes.TrimSpace(head), []byte("<?xml")) && !bytes.Contains(head, []byte("<rss"))
end:
	return isDump, err
}

// siteHost is the host of the site's home URL.
func siteHost(site *wpsrc.Site) (host string) {
	var hosts []string

	hosts = siteHosts(site)
	if len(hosts) > 0 {
		host = hosts[0]
	}
	return host
}

// siteHosts lists the hosts of the site's home and site URLs.
func siteHosts(site *wpsrc.Site) (hosts []string) {
	var u *url.URL
	var err error
	var h string

	for _, opt := range []string{wpsrc.HomeOption, wpsrc.SiteURLOption} {
		u, err = url.Parse(site.Options[opt])
		if err != nil || u.Host == "" {
			continue
		}
		h = strings.ToLower(u.Hostname())
		if !containsStr(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func containsStr(list []string, s string) (found bool) {
	for _, v := range list {
		if v == s {
			found = true
			break
		}
	}
	return found
}

// relTo returns fp relative to dir when that is shorter, else absolute.
func relTo(dir dt.DirPath, fp dt.Filepath) (out string) {
	var rel string
	var err error
	var abs dt.Filepath

	if fp == "" {
		goto end
	}
	abs, err = fp.Abs()
	if err != nil {
		out = string(fp)
		goto end
	}
	out = string(abs)
	rel, err = filepath.Rel(string(dir), string(abs))
	if err != nil || strings.Count(rel, "..") > 3 {
		goto end
	}
	out = rel
end:
	return out
}
