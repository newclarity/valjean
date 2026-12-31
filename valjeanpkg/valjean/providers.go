package valjean

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/providers"
	"github.com/newclarity/valjean/services/dns"
)

const (
	pagesAPI = "https://api.github.com/repos/newclarity/valjean/git/"
	// pagesFile holds downloaded provider pages, in Valjean's config folder.
	pagesFile = "provider-pages.json"
	// maxPage is far more than any page needs.
	maxPage = 1 << 20
)

// DownloadedPages is the file that dns update writes.
type DownloadedPages struct {
	// BuiltIn identifies the pages inside the Valjean that downloaded these.
	// Another version of Valjean has its own, which may be newer.
	BuiltIn string `json:"built_in"`
	// Pages holds each page's text by its path, such as host/github-pages.md.
	Pages map[string]string `json:"pages"`
}

// builtInID identifies the pages inside this program.
func builtInID(catalog *dns.Catalog) string {
	var all strings.Builder

	for _, page := range catalog.Pages() {
		all.WriteString(page.Path() + " " + blobID(page.Text) + "\n")
	}
	return blobID(all.String())
}

// blobID is Git's ID for a file with this text, which GitHub lists.
func blobID(text string) string {
	sum := sha1.Sum([]byte("blob " + strconv.Itoa(len(text)) + "\x00" + text))
	return hex.EncodeToString(sum[:])
}

// loadCatalog reads the provider pages: the downloaded ones when there are
// any for this version of Valjean, or else those inside it.
func loadCatalog() (catalog *dns.Catalog, err error) {
	var fp dt.Filepath
	var exists bool
	var data []byte
	var file DownloadedPages

	catalog, err = providers.BuiltIn()
	if err != nil {
		goto end
	}
	fp, err = pagesFilepath()
	if err != nil {
		goto end
	}
	exists, err = fp.Exists()
	if err != nil || !exists {
		goto end
	}
	data, err = fp.ReadFile()
	if err != nil {
		goto end
	}
	err = json.Unmarshal(data, &file)
	if err != nil || file.BuiltIn != builtInID(catalog) {
		goto end
	}
	catalog, err = catalogOf(file.Pages)
end:
	if err != nil {
		err = NewErr(ErrReadingPages, fp.ErrKV(), err)
	}
	return catalog, err
}

// catalogOf reads pages by their paths, and refuses any that a contributed
// page's checks would.
func catalogOf(pages map[string]string) (catalog *dns.Catalog, err error) {
	var errs []error

	catalog, err = dns.NewCatalog(pages)
	if err != nil {
		goto end
	}
	for _, page := range catalog.Pages() {
		errs = append(errs, providers.CheckPage(page))
	}
	err = CombineErrs(errs)
end:
	return catalog, err
}

// pagesFilepath is in $XDG_CONFIG_HOME or ~/.config, like the token.
func pagesFilepath() (fp dt.Filepath, err error) {
	var dir dt.DirPath

	dir = dt.DirPath(os.Getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		dir, err = dt.UserHomeDir()
		if err != nil {
			goto end
		}
		dir = dt.DirPathJoin(dir, ".config")
	}
	fp = dt.FilepathJoin3(dir, ConfigSlug, pagesFile)
end:
	return fp, err
}

// remotePages lists the IDs of the pages on Valjean's main branch, by path.
func remotePages(ctx context.Context) (ids map[string]string, err error) {
	var data []byte
	var tree struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			SHA  string `json:"sha"`
		} `json:"tree"`
	}

	data, err = download(ctx, pagesAPI+"trees/main:providers?recursive=1", "application/vnd.github+json")
	if err != nil {
		goto end
	}
	err = json.Unmarshal(data, &tree)
	if err != nil {
		goto end
	}
	ids = map[string]string{}
	for _, f := range tree.Tree {
		if f.Type == "blob" && strings.Count(f.Path, "/") == 1 && strings.HasSuffix(f.Path, ".md") {
			ids[f.Path] = f.SHA
		}
	}
	if len(ids) == 0 {
		err = NewErr(ErrDownloadingPages, "reason", "GitHub lists none")
	}
end:
	return ids, err
}

func download(ctx context.Context, url, accept string) (data []byte, err error) {
	var req *http.Request
	var resp *http.Response
	var client http.Client

	client.Timeout = 30 * time.Second
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		goto end
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", AppName)
	resp, err = client.Do(req)
	if err != nil {
		goto end
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxPage))
	err = CombineErrs([]error{err, resp.Body.Close()})
	if err == nil && resp.StatusCode != http.StatusOK {
		err = NewErr(ErrDownloadingPages, "url", url, "status", resp.StatusCode)
	}
end:
	return data, err
}

// tellNewerPages says when Valjean's main branch has other pages. Without a
// connection it says nothing, since the check itself doesn't need them.
func tellNewerPages(ctx context.Context, w cliutil.Writer) {
	var ids map[string]string
	var catalog *dns.Catalog
	var err error
	var cancel context.CancelFunc

	ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ids, err = remotePages(ctx)
	if err != nil {
		return
	}
	catalog, err = loadCatalog()
	if err == nil && !maps.Equal(ids, pageIDs(catalog)) {
		w.Printf("Newer pages about hosts and email providers are available. To see what changed and use them, run: %s dns update\n", ExeName)
	}
}

func pageIDs(catalog *dns.Catalog) (ids map[string]string) {
	ids = map[string]string{}
	for _, page := range catalog.Pages() {
		ids[page.Path()] = blobID(page.Text)
	}
	return ids
}

// UpdateDNSPages downloads the newest provider pages and shows what changed.
func UpdateDNSPages(args DNSArgs) (err error) {
	var old, builtIn, latest *dns.Catalog
	var ids, have map[string]string
	var file DownloadedPages
	var data []byte
	var fp dt.Filepath

	builtIn, err = providers.BuiltIn()
	if err != nil {
		goto end
	}
	old, err = loadCatalog()
	if err != nil {
		// A damaged file is about to be replaced.
		old = builtIn
	}
	ids, err = remotePages(args.Context)
	if err != nil {
		err = NewErr(ErrUpdatingPages, err)
		goto end
	}
	have = pageIDs(old)
	if maps.Equal(ids, have) {
		args.Writer.Printf("the provider pages are the newest\n")
		goto end
	}
	file = DownloadedPages{BuiltIn: builtInID(builtIn), Pages: map[string]string{}}
	for _, name := range slices.Sorted(maps.Keys(ids)) {
		data, err = download(args.Context, pagesAPI+"blobs/"+ids[name], "application/vnd.github.raw+json")
		if err == nil && blobID(string(data)) != ids[name] {
			err = NewErr(ErrDownloadingPages, "page", name, "reason", "it isn't what GitHub lists")
		}
		if err != nil {
			err = NewErr(ErrUpdatingPages, err)
			goto end
		}
		file.Pages[name] = string(data)
	}
	latest, err = catalogOf(file.Pages)
	if err != nil {
		err = NewErr(ErrNeedsNewerPages, err)
		goto end
	}
	reportPages(args.Writer, old, latest)
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: nothing written\n")
		goto end
	}
	fp, err = writePages(file)
	if err != nil {
		goto end
	}
	args.Writer.Printf("wrote %s\nRun %s dns check again to see what this changes for your site.\n", fp, ExeName)
end:
	return err
}

func writePages(file DownloadedPages) (fp dt.Filepath, err error) {
	var data []byte

	fp, err = pagesFilepath()
	if err != nil {
		goto end
	}
	data, err = json.MarshalIndent(file, "", "  ")
	if err != nil {
		goto end
	}
	err = fp.Dir().MkdirAll(0o755)
	if err != nil {
		goto end
	}
	err = fp.WriteFile(append(data, '\n'), 0o644)
end:
	if err != nil {
		err = NewErr(ErrUpdatingPages, fp.ErrKV(), err)
	}
	return fp, err
}

// reportPages shows each page that is new, gone or different, with the
// records that changed.
func reportPages(w cliutil.Writer, old, latest *dns.Catalog) {
	var before, after map[string]*dns.Page

	before, after = byPath(old), byPath(latest)
	for _, name := range slices.Sorted(maps.Keys(after)) {
		if before[name] == nil {
			w.Printf("new: %s\n", name)
			reportRecords(w, nil, after[name].Lines())
			continue
		}
		if before[name].Text == after[name].Text {
			continue
		}
		w.Printf("changed: %s\n", name)
		if slices.Equal(before[name].Lines(), after[name].Lines()) {
			w.Printf("  only its text; the records are the same\n")
		}
		reportRecords(w, before[name].Lines(), after[name].Lines())
	}
	for _, name := range slices.Sorted(maps.Keys(before)) {
		if after[name] == nil {
			w.Printf("gone: %s\n", name)
			reportRecords(w, before[name].Lines(), nil)
		}
	}
}

func reportRecords(w cliutil.Writer, before, after []string) {
	for _, line := range before {
		if !slices.Contains(after, line) {
			w.Printf("  - %s\n", line)
		}
	}
	for _, line := range after {
		if !slices.Contains(before, line) {
			w.Printf("  + %s\n", line)
		}
	}
}

func byPath(catalog *dns.Catalog) (pages map[string]*dns.Page) {
	pages = map[string]*dns.Page{}
	for _, page := range catalog.Pages() {
		pages[page.Path()] = page
	}
	return pages
}
