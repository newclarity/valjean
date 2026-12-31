package migrate

import (
	"bytes"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

// defaultTablePrefix is the table prefix WordPress installs with.
const defaultTablePrefix = "wp_"

// reNotKeyChars matches what a site key may not hold.
var reNotKeyChars = regexp.MustCompile(`[^a-z0-9-]+`)

// StarterArgs is what Starters needs.
type StarterArgs struct {
	// Sources are WXR exports and database dumps, in any order. Files for
	// the same site (by its home URL) become one site file.
	Sources []dt.Filepath
	// OutDir is where the site files will be written; their source paths
	// are made relative to it.
	OutDir dt.DirPath
	// TablePrefix picks one site of a dump that holds several. Empty means
	// every site in it gets a site file.
	TablePrefix string
	// Warn, when set, is told of each site skipped because it names no
	// home URL.
	Warn func(format string, args ...any)
	// DNS, when set, writes the dns: part of a site file.
	DNS func(sf *StarterFile, hosts []string) (text string, err error)
	// Full writes every setting into the site files, commented out.
	Full bool
}

// StarterFile is one site file to write.
type StarterFile struct {
	Filepath dt.Filepath
	Key      string
	Domain   string
	WXR      dt.Filepath
	Dump     dt.Filepath
	// Prefix is the dump's table prefix for this site.
	Prefix string
	Text   string
	Posts  int
	Pages  int
	// name is the file name without .yaml, and the key's source.
	name string
	// dumpSite is the site already read from Dump.
	dumpSite *wpsrc.Site
}

// starterSet gathers the sources of each site, by domain.
type starterSet struct {
	args   StarterArgs
	byName map[string]*StarterFile
	names  []string
}

// Starters loads each source and drafts one site file per WordPress site.
func Starters(args StarterArgs) (files []*StarterFile, err error) {
	var set *starterSet
	var sf *StarterFile
	var isDump bool
	var site *wpsrc.Site
	var sites []wpsrc.DumpSite

	set = &starterSet{args: args, byName: map[string]*StarterFile{}}
	for _, src := range args.Sources {
		isDump, err = isDumpFile(src)
		if err != nil {
			goto end
		}
		if isDump && args.TablePrefix == "" {
			sites, err = wpsrc.LoadDumpSites(wpsrc.LoadDumpArgs{Filepath: src})
			if err != nil {
				goto end
			}
			// WordPress's default prefix keeps the plain name when another
			// site of the dump has the same domain.
			sort.SliceStable(sites, func(i, j int) bool {
				return sites[i].Prefix == defaultTablePrefix && sites[j].Prefix != defaultTablePrefix
			})
			for _, ds := range sites {
				err = set.add(src, true, ds.Prefix, ds.Site, len(sites) > 1)
				if err != nil {
					goto end
				}
			}
			continue
		}
		site, err = loadOne(src, isDump, args.TablePrefix)
		if err != nil {
			goto end
		}
		err = set.add(src, isDump, args.TablePrefix, site, false)
		if err != nil {
			goto end
		}
	}
	sort.Strings(set.names)
	for _, name := range set.names {
		sf = set.byName[name]
		err = sf.draft(args)
		if err != nil {
			goto end
		}
		files = append(files, sf)
	}
end:
	return files, err
}

// add files one source of one site under the site's domain. A site of a
// dump that holds several is skipped, with a warning, when it names no home
// URL; and named after its domain and table prefix when another site of the
// same dump has its domain, as a copy of a site in one database has.
func (s *starterSet) add(src dt.Filepath, isDump bool, prefix string, site *wpsrc.Site, oneOfMany bool) (err error) {
	var domain, name string
	var sf *StarterFile

	domain = siteHost(site)
	if domain == "" && oneOfMany {
		s.warn("%s: the site with table prefix %s names no home URL; skipped", src.Base(), prefix)
		goto end
	}
	if domain == "" {
		err = NewErr(ErrNoHomeURL, src.ErrKV())
		goto end
	}
	name = strings.TrimPrefix(domain, "www.") + homePathName(site)
	sf = s.byName[name]
	if sf != nil && isDump && sf.Dump == src {
		name += "-" + strings.ReplaceAll(strings.TrimSuffix(prefix, "_"), "_", "-")
		sf = s.byName[name]
	}
	if sf == nil {
		sf = &StarterFile{Domain: domain, name: name}
		s.byName[name] = sf
		s.names = append(s.names, name)
	}
	err = sf.setSource(src, isDump)
	if err != nil {
		goto end
	}
	if isDump {
		sf.Prefix = prefix
		sf.dumpSite = site
	}
end:
	return err
}

func (s *starterSet) warn(format string, args ...any) {
	if s.args.Warn != nil {
		s.args.Warn(format, args...)
	}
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

	result, err = wpsrc.Load(wpsrc.LoadArgs{WXR: sf.WXR, Dump: sf.Dump, TablePrefix: sf.Prefix, DumpSite: sf.dumpSite})
	if err != nil {
		goto end
	}
	sf.Key = strings.Trim(reNotKeyChars.ReplaceAllString(sf.name, "-"), "-")
	sf.Filepath = dt.FilepathJoin(args.OutDir, sf.name+".yaml")
	sa = sitespec.StarterArgs{
		Key:         sf.Key,
		Domains:     siteHosts(result.Site),
		WXR:         relTo(args.OutDir, sf.WXR),
		Dump:        relTo(args.OutDir, sf.Dump),
		TablePrefix: result.TablePrefix,
		Terms:       map[string]map[string]int{},
		TermNames:   result.Site.TermNames,
		Menus:       starterMenus(result.Site),
		PostTypes:   map[string]int{},
		Full:        args.Full,
	}
	for _, post := range result.Site.Posts {
		sf.count(result.Site, post, &sa)
	}
	sa.Forms = hasForm(result.Site)
	if args.DNS != nil {
		sa.DNS, err = args.DNS(sf, sa.Domains)
		if err != nil {
			goto end
		}
	}
	sf.Text = sitespec.Starter(sa)
end:
	return err
}

// count adds one post to the starter's term counts and statistics.
func (sf *StarterFile) count(site *wpsrc.Site, post *wpsrc.Post, sa *sitespec.StarterArgs) {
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
		if hadAddress(site, post) {
			sa.PostTypes[post.Type]++
		}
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

// hasForm reports whether a page, post or widget shows a form that may convert.
func hasForm(site *wpsrc.Site) (has bool) {
	for _, post := range site.SortedPosts() {
		if has {
			break
		}
		if post.Status == wpsrc.PublishStatus && (post.Type == wpsrc.PostType || post.Type == wpsrc.PageType || post.Type == patternType) {
			has = siteHasForm(site, post.Content)
		}
	}
	for _, kind := range []string{"text", "block", "custom_html"} {
		v, _ := wpsrc.ParsePHP(site.Options[wpsrc.WidgetOptionPrefix+kind])
		all, _ := v.(wpsrc.PHPArray)
		for _, item := range all {
			set, _ := item.Value.(wpsrc.PHPArray)
			has = has || siteHasForm(site, set.Text("text")+set.Text("content"))
		}
	}
	return has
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

// isDumpFile tells a SQL dump from a WXR export by extension, else by
// content. A compressed file or archive is taken to hold a dump.
func isDumpFile(src dt.Filepath) (isDump bool, err error) {
	var data []byte
	var head []byte

	switch strings.ToLower(string(src.Ext())) {
	case ".sql", ".gz", ".tgz", ".zip":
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
// homePathName is the path of the site's home URL as a name suffix, such
// as "-blog" for a site of a subdirectory network at example.com/blog/;
// empty for a site at the root.
func homePathName(site *wpsrc.Site) (name string) {
	var u *url.URL
	var err error
	var path string

	u, err = url.Parse(site.Options[wpsrc.HomeOption])
	if err != nil {
		goto end
	}
	path = strings.Trim(strings.ToLower(u.Path), "/")
	if path == "" {
		goto end
	}
	name = "-" + strings.Trim(reNotKeyChars.ReplaceAllString(path, "-"), "-")
end:
	return name
}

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
