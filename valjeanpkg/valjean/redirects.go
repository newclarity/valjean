package valjean

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/migrate"
	"github.com/newclarity/valjean/oldurls"
	"github.com/newclarity/valjean/sitespec"
)

// maxListed is how many differences or misses an error report names.
const maxListed = 20

// RedirectsArgs is what the redirects commands need.
type RedirectsArgs struct {
	SiteFiles []string
	// Public and List, when not empty, replace paths.public and
	// paths.redirect_list from config.
	Public  string
	List    string
	Options *Options
	Config  *Config
	Writer  cliutil.Writer
}

// redirectSources is everything a redirect list is made from.
type redirectSources struct {
	resolver *oldurls.Resolver
	list     dt.Filepath
	ids      map[string]map[string]string
	// hosts maps a host name without www. to its site's key.
	hosts map[string]string
}

// BuildRedirects writes the redirect list for a built Hugo site.
func BuildRedirects(args RedirectsArgs) (err error) {
	var src *redirectSources
	var res *oldurls.Result

	src, err = loadRedirects(args)
	if err != nil {
		goto end
	}
	res = src.resolver.List()
	args.Writer.Printf("redirects %d; left out: %d still served, %d skipped, %d a server may rewrite, %d lead nowhere\n",
		len(res.List), res.Served, res.Skipped, len(res.Unlistable), len(res.Nowhere))
	for _, p := range res.Unlistable {
		args.Writer.V2().Printf("  may be rewritten %s\n", p)
	}
	for _, p := range res.Nowhere {
		args.Writer.V2().Printf("  leads nowhere %s\n", p)
	}
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: nothing written\n")
		goto end
	}
	err = src.list.Dir().MkdirAll(0o755)
	if err != nil {
		err = NewErr(ErrWritingList, src.list.ErrKV(), err)
		goto end
	}
	err = src.list.WriteFile(res.List.Encode(), 0o644)
	if err != nil {
		err = NewErr(ErrWritingList, src.list.ErrKV(), err)
		goto end
	}
	args.Writer.Printf("wrote %s\n", src.list)
end:
	return err
}

// CheckRedirects fails when the redirect list is not what BuildRedirects
// would write now. It prints nothing when the list is up to date.
func CheckRedirects(args RedirectsArgs) (err error) {
	var src *redirectSources
	var have oldurls.List
	var diffs []string

	src, err = loadRedirects(args)
	if err != nil {
		goto end
	}
	have, err = src.readList()
	if err != nil {
		goto end
	}
	diffs = have.Diff(src.resolver.List().List)
	if len(diffs) == 0 {
		goto end
	}
	printSome(args.Writer, diffs)
	err = NewErr(oldurls.ErrStaleList, src.list.ErrKV(), "differences", len(diffs), "fix", "run valjean redirects build and commit the list")
end:
	return err
}

// ReplayArgs is what ReplayRedirects needs.
type ReplayArgs struct {
	RedirectsArgs
	// URLs is a TSV file of old URLs and where each should land; Old and New
	// name its columns.
	URLs string
	Old  string
	New  string
}

// ReplayRedirects fails when any old URL in a file does not land where the
// file says. It prints nothing when they all do.
func ReplayRedirects(args ReplayArgs) (err error) {
	var src *redirectSources
	var list oldurls.List
	var requests []oldurls.Request
	var res *oldurls.ReplayResult
	var lines []string

	src, err = loadRedirects(args.RedirectsArgs)
	if err != nil {
		goto end
	}
	list, err = src.readList()
	if err != nil {
		goto end
	}
	requests, err = src.readRequests(args)
	if err != nil {
		goto end
	}
	res = src.resolver.Replay(list, requests)
	args.Writer.V2().Printf("landed %d, skipped %d, missed %d\n", res.Landed, res.Skipped, len(res.Misses))
	if len(res.Misses) == 0 {
		goto end
	}
	for _, m := range res.Misses {
		lines = append(lines, missLine(m))
	}
	printSome(args.Writer, lines)
	err = NewErr(oldurls.ErrReplayMisses, "misses", len(res.Misses), "replayed", len(requests))
end:
	return err
}

func missLine(m oldurls.Miss) (line string) {
	line = m.Request.Path
	if m.Request.Query != "" {
		line += "?" + m.Request.Query
	}
	if m.Got == "" {
		line += " lands nowhere"
	} else {
		line += " lands on " + m.Got
	}
	return line + ", want " + m.Request.Want
}

// printSome prints the first lines, or all of them at -v 2.
func printSome(w cliutil.Writer, lines []string) {
	for i, line := range lines {
		if i < maxListed {
			w.Printf("  %s\n", line)
			continue
		}
		w.V2().Printf("  %s\n", line)
	}
	if len(lines) > maxListed {
		w.Printf("  %d in all; -v 2 lists every one\n", len(lines))
	}
}

// loadRedirects reads redirects.json, the old URLs, the site files and the
// Hugo build.
func loadRedirects(args RedirectsArgs) (src *redirectSources, err error) {
	var siteDir, public dt.DirPath
	var fps []dt.Filepath
	var specs []*sitespec.Spec
	var rd *migrate.Redirects
	var ra oldurls.Args

	siteDir, err = args.Options.SiteDir()
	if err != nil {
		err = NewErr(ErrInvalidSiteDir, "site", args.Options.Site, err)
		goto end
	}
	public = dt.DirPathJoin(siteDir, args.Config.Paths.Public)
	if args.Public != "" {
		public, err = absDirPath(args.Public)
		if err != nil {
			err = NewErr(ErrInvalidPath, "path", args.Public, err)
			goto end
		}
	}
	src = &redirectSources{hosts: map[string]string{}}
	src.list = dt.FilepathJoin(siteDir, args.Config.Paths.RedirectList)
	if args.List != "" {
		src.list, err = absFilepath(args.List)
		if err != nil {
			err = NewErr(ErrInvalidPath, "path", args.List, err)
			goto end
		}
	}
	fps, err = parseFilepaths(args.SiteFiles)
	if err != nil {
		goto end
	}
	specs, err = sitespec.LoadAll(fps)
	if err != nil {
		goto end
	}
	rd, err = readRedirectsJSON(dt.FilepathJoin(siteDir, args.Config.Paths.RedirectsJSON))
	if err != nil {
		goto end
	}
	src.ids = rd.IDs
	ra, err = resolverArgs(rd, specs, dt.FilepathJoin(siteDir, args.Config.Paths.OldURLs))
	if err != nil {
		goto end
	}
	for _, spec := range specs {
		for _, d := range spec.Domains {
			src.hosts[bareHost(d)] = spec.Key
		}
	}
	ra.Build, err = oldurls.OpenBuild(public)
	if err != nil {
		goto end
	}
	src.resolver, err = oldurls.New(ra)
end:
	return src, err
}

func readRedirectsJSON(fp dt.Filepath) (rd *migrate.Redirects, err error) {
	var data []byte

	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingRedirects, fp.ErrKV(), err)
		goto end
	}
	rd = &migrate.Redirects{}
	err = json.Unmarshal(data, rd)
	if err != nil {
		err = NewErr(ErrReadingRedirects, fp.ErrKV(), err)
	}
end:
	return rd, err
}

// resolverArgs combines redirects.json with the site files. redirects.json
// wins, since it is what the site publishes and may have been edited since
// the conversion.
func resolverArgs(rd *migrate.Redirects, specs []*sitespec.Spec, oldURLs dt.Filepath) (ra oldurls.Args, err error) {
	var paths []string
	var fp dt.Filepath
	var exists, found bool

	ra = oldurls.Args{Exact: map[string]string{}, TermPages: map[string]string{}}
	for from, to := range rd.Exact {
		ra.Exact[strings.ToLower(from)] = to
	}
	for _, r := range rd.Rules {
		ra.Rules = append(ra.Rules, oldurls.Rule{From: r[0], To: r[1]})
	}
	// Without the file, as on a site converted before valjean wrote it, the
	// list still covers redirects.json, aliases and old_urls files.
	exists, err = oldURLs.Exists()
	if err != nil {
		err = NewErr(ErrReadingURLs, oldURLs.ErrKV(), err)
		goto end
	}
	if exists {
		ra.OldPaths, err = readPaths(oldURLs, migrate.OldPathColumn)
		if err != nil {
			goto end
		}
	}
	for _, spec := range specs {
		for from, to := range spec.Redirects.Exact {
			_, found = ra.Exact[strings.ToLower(from)]
			if !found {
				ra.Exact[strings.ToLower(from)] = to
				ra.OldPaths = append(ra.OldPaths, from)
			}
		}
		for _, r := range spec.Redirects.Rules {
			ra.Rules = append(ra.Rules, oldurls.Rule{From: r.From, To: r.To})
		}
		for _, f := range spec.Redirects.OldURLs {
			fp, err = spec.Path(f.Path)
			if err != nil {
				err = NewErr(ErrInvalidPath, "path", f.Path, err)
				goto end
			}
			paths, err = readPaths(fp, f.Column)
			if err != nil {
				goto end
			}
			ra.OldPaths = append(ra.OldPaths, paths...)
		}
		ra.Skip = append(ra.Skip, spec.Redirects.Skip...)
		for tax, path := range spec.Redirects.TermPages {
			ra.TermPages[tax] = path
		}
	}
end:
	return ra, err
}

func (src *redirectSources) readList() (list oldurls.List, err error) {
	var data []byte

	data, err = src.list.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingList, src.list.ErrKV(), err)
		goto end
	}
	list, err = oldurls.ParseList(data)
	if err != nil {
		err = WithErr(err, src.list.ErrKV())
	}
end:
	return list, err
}

// readRequests reads the file to replay.
func (src *redirectSources) readRequests(args ReplayArgs) (requests []oldurls.Request, err error) {
	var fp dt.Filepath
	var rows [][]string
	var u *url.URL
	var req oldurls.Request

	fp, err = absFilepath(args.URLs)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", args.URLs, err)
		goto end
	}
	rows, err = readColumns(fp, args.Old, args.New)
	if err != nil {
		goto end
	}
	for _, row := range rows {
		u, err = url.Parse(row[0])
		if err != nil {
			err = NewErr(ErrReadingURLs, fp.ErrKV(), "url", row[0], err)
			goto end
		}
		req = oldurls.Request{Path: rootPath(u), Query: u.RawQuery, Want: row[1]}
		req.IDs, err = src.idsFor(u)
		if err != nil {
			err = WithErr(err, fp.ErrKV(), "url", row[0])
			goto end
		}
		requests = append(requests, req)
	}
	if len(requests) == 0 {
		err = NewErr(oldurls.ErrNothingReplay, fp.ErrKV())
	}
end:
	return requests, err
}

// idsFor returns the post IDs of the site a shortlink was requested from.
// Without a host that can only be known when there is one site.
func (src *redirectSources) idsFor(u *url.URL) (ids map[string]string, err error) {
	var key string
	var ok bool

	if u.RawQuery == "" {
		goto end
	}
	key, ok = src.hosts[bareHost(u.Hostname())]
	switch {
	case ok:
		ids = src.ids[key]
	case len(src.ids) == 1:
		for _, ids = range src.ids {
			break
		}
	case oldurls.IsShortlink(rootPath(u), u.RawQuery):
		err = NewErr(ErrUnknownHost, "host", u.Hostname())
	}
end:
	return ids, err
}

// readPaths reads the URL paths in one column of a TSV file, or one per line
// when column is empty. Each may be a full URL; any query is dropped.
func readPaths(fp dt.Filepath, column string) (paths []string, err error) {
	var rows [][]string
	var u *url.URL

	rows, err = readColumns(fp, column)
	if err != nil {
		goto end
	}
	for _, row := range rows {
		u, err = url.Parse(row[0])
		if err != nil {
			// Logs hold malformed requests, which no list can match.
			err = nil
			continue
		}
		paths = append(paths, rootPath(u))
	}
end:
	return paths, err
}

// readColumns reads the named columns of a TSV file with a header row,
// leaving out rows where any is empty. One empty name reads whole lines from
// a file without a header. Blank lines and # comments are ignored.
func readColumns(fp dt.Filepath, names ...string) (rows [][]string, err error) {
	var data []byte
	var fields, row []string
	var cols []int
	var line string

	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingURLs, fp.ErrKV(), err)
		goto end
	}
	if len(names) == 1 && names[0] == "" {
		cols = []int{0}
	}
	for line = range strings.Lines(string(data)) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields = strings.Split(line, "\t")
		if cols == nil {
			cols, err = columnIndexes(fields, names)
			if err != nil {
				err = WithErr(err, fp.ErrKV())
				goto end
			}
			continue
		}
		row = nil
		for _, c := range cols {
			if c < len(fields) && strings.TrimSpace(fields[c]) != "" {
				row = append(row, strings.TrimSpace(fields[c]))
			}
		}
		if len(row) == len(cols) {
			rows = append(rows, row)
		}
	}
end:
	return rows, err
}

func columnIndexes(header, names []string) (cols []int, err error) {
	var at int

	for _, name := range names {
		at = -1
		for i, h := range header {
			if strings.TrimSpace(h) == name {
				at = i
				break
			}
		}
		if at < 0 {
			err = NewErr(ErrNoSuchColumn, "column", name, "header", strings.Join(header, ", "))
			goto end
		}
		cols = append(cols, at)
	}
end:
	return cols, err
}

// rootPath is a URL's path as written, "/" when it has none.
func rootPath(u *url.URL) (path string) {
	path = u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return path
}

func bareHost(host string) string {
	return strings.TrimPrefix(strings.ToLower(host), "www.")
}
