package valjeanpkg_test

import (
	"bytes"
	"errors"
	"flag"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-cfgstore"
	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-cliutil/cliutiltest"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/migrate"
	"github.com/newclarity/valjean/oldurls"
	"github.com/newclarity/valjean/services"
	"github.com/newclarity/valjean/services/cloudflare/cloudflaretest"
	_ "github.com/newclarity/valjean/valjeanpkg"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var update = flag.Bool("update", false, "rewrite testdata/golden from this run's output")

var updateContracts = flag.Bool("update-contracts", false, "rewrite schemas/ and add missing contracts")

const (
	siteFile  = "../testdata/example/example.test.yaml"
	goldenDir = "../testdata/golden"
)

func TestMain(m *testing.M) {
	flag.Parse()
	err := dt.EnsureUserHomeDir()
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// testConfig is the default config with downloads off and every optional
// output on, so the run needs no network and covers every writer. It never
// reads or writes a config file.
func testConfig(cliutil.ConfigArgs) (cliutil.Config, error) {
	c := &valjean.Config{}
	err := c.ApplyDefaults(cfgstore.DefaultsArgs{})
	c.Media.Download = false
	c.Outputs.DateArchives = true
	c.Outputs.TermsJSON = true
	// Every format but cloudflare, which writes the same _redirects as netlify.
	c.Redirects.Formats = []string{migrate.NetlifyFormat, migrate.ApacheFormat, migrate.NginxFormat}
	return c, err
}

func run(t *testing.T, words ...string) cliutiltest.Result {
	t.Helper()
	return cliutiltest.Run(t, cliutiltest.Args{
		CommandLine: words,
		Config:      testConfig,
		Options:     valjean.NewOptions,
		AppInfo:     valjean.AppInfo(),
	})
}

const hugoTOML = "baseURL = \"https://example.test/\"\ntitle = \"Example\"\n"

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	err := os.WriteFile(path, []byte(text), 0o644)
	if err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConvertGolden(t *testing.T) {
	site := t.TempDir()
	writeFile(t, filepath.Join(site, "hugo.toml"), hugoTOML)
	res := run(t, "convert", "--site", site, siteFile)
	if res.Err != nil {
		t.Fatalf("convert failed: %v\nstdout:\n%s", res.Err, res.Stdout)
	}
	if !strings.Contains(res.Stdout, "wrote 5 pages") {
		t.Errorf("unexpected report:\n%s", res.Stdout)
	}
	if *update {
		err := os.RemoveAll(goldenDir)
		if err != nil {
			t.Fatal(err)
		}
		err = os.CopyFS(goldenDir, os.DirFS(site))
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	got := readTree(t, site)
	want := readTree(t, goldenDir)
	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("missing %s", name)
			continue
		}
		if !bytes.Equal(g, w) {
			t.Errorf("%s differs from the golden file\n--- got\n%s\n--- want\n%s", name, g, w)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("unexpected file %s (run go test ./valjeanpkg -update to accept it)", name)
		}
	}
}

func readTree(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		files[filepath.ToSlash(rel)] = data
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestConvertRefusesExistingContent(t *testing.T) {
	site := t.TempDir()
	res := run(t, "convert", "--site", site, siteFile)
	if res.Err != nil {
		t.Fatalf("first convert failed: %v", res.Err)
	}
	res = run(t, "convert", "--site", site, siteFile)
	if !errors.Is(res.Err, migrate.ErrExistingContent) || res.ExitCode == 0 {
		t.Errorf("second convert: err = %v, exit %d; want ErrExistingContent", res.Err, res.ExitCode)
	}
	res = run(t, "convert", "--force", "--site", site, siteFile)
	if res.Err != nil {
		t.Errorf("convert --force failed: %v", res.Err)
	}
}

func TestDryRunAndCheckWriteNothing(t *testing.T) {
	site := t.TempDir()
	for _, words := range [][]string{
		{"convert", "--dry-run", "--site", site, siteFile},
		{"check", "--site", site, siteFile},
	} {
		res := run(t, words...)
		if res.Err != nil {
			t.Fatalf("%v failed: %v", words, res.Err)
		}
		if !strings.Contains(res.Stdout, "converted 5, drafts 1") {
			t.Errorf("%v report:\n%s", words, res.Stdout)
		}
	}
	entries, err := os.ReadDir(site)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("dry run and check wrote %d entries", len(entries))
	}
}

func TestInit(t *testing.T) {
	dir := t.TempDir()
	sources := []string{"../testdata/example/export.xml", "../testdata/example/db.sql"}
	res := run(t, append([]string{"init", "--dir", dir}, sources...)...)
	if res.Err != nil {
		t.Fatalf("init failed: %v", res.Err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "example.test.yaml"))
	if err != nil {
		t.Fatalf("site file not written: %v", err)
	}
	for _, want := range []string{"key: example-test", "table_prefix: wp_", "news: news  # 2, News & Notes", "redash: false"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("site file lacks %q:\n%s", want, data)
		}
	}
	res = run(t, append([]string{"init", "--dir", dir}, sources...)...)
	if !errors.Is(res.Err, valjean.ErrSiteFileExists) {
		t.Errorf("second init: err = %v, want ErrSiteFileExists", res.Err)
	}
	res = run(t, append([]string{"init", "--force", "--dir", dir}, sources...)...)
	if res.Err != nil {
		t.Errorf("init --force failed: %v", res.Err)
	}
}

func TestHelp(t *testing.T) {
	res := run(t, "help")
	if res.Err != nil {
		t.Fatalf("help failed: %v", res.Err)
	}
	for _, cmd := range []string{"init", "check", "convert"} {
		if !strings.Contains(res.Stdout, cmd) {
			t.Errorf("help lacks %s:\n%s", cmd, res.Stdout)
		}
	}
}

func TestPermalinks(t *testing.T) {
	const post = "content/posts/2020/hello-world/index.md"
	const tomlBlock = "[permalinks]\n  posts = \"/:year/:contentbasename/\"\n"

	t.Run("appends once and drops url", func(t *testing.T) {
		site := t.TempDir()
		config := filepath.Join(site, "hugo.toml")
		writeFile(t, config, hugoTOML)
		res := run(t, "convert", "--site", site, siteFile)
		if res.Err != nil {
			t.Fatalf("convert failed: %v", res.Err)
		}
		first := readFile(t, config)
		if !strings.HasPrefix(first, hugoTOML) || !strings.HasSuffix(first, tomlBlock) {
			t.Errorf("hugo.toml after convert:\n%s", first)
		}
		if strings.Contains(readFile(t, filepath.Join(site, post)), "\nurl:") {
			t.Errorf("post kept url: though the permalinks rule matches it")
		}
		res = run(t, "convert", "--force", "--site", site, siteFile)
		if res.Err != nil {
			t.Fatalf("second convert failed: %v", res.Err)
		}
		if got := readFile(t, config); got != first {
			t.Errorf("second run changed hugo.toml:\n%s", got)
		}
		if strings.Contains(readFile(t, filepath.Join(site, post)), "\nurl:") {
			t.Errorf("second run brought url: back")
		}
	})

	t.Run("appends YAML to hugo.yaml", func(t *testing.T) {
		site := t.TempDir()
		config := filepath.Join(site, "hugo.yaml")
		writeFile(t, config, "title: Example")
		res := run(t, "convert", "--site", site, siteFile)
		if res.Err != nil {
			t.Fatalf("convert failed: %v", res.Err)
		}
		want := "title: Example\n\n# Added by valjean: WordPress permalinks for converted posts.\n" +
			"permalinks:\n  posts: \"/:year/:contentbasename/\"\n"
		if got := readFile(t, config); got != want {
			t.Errorf("hugo.yaml = %q, want %q", got, want)
		}
	})

	for _, tc := range []struct {
		name, file, text, reason string
	}{
		{"existing permalinks", "hugo.toml", hugoTOML + "[permalinks]\n  posts = \"/:slug/\"\n", "already sets permalinks"},
		{"nested permalinks", "hugo.yaml", "languages:\n  en:\n    permalinks:\n      posts: /:slug/\n", "already sets permalinks"},
		{"JSON config", "hugo.json", "{}", "is JSON"},
		{"no config", "", "", "no Hugo config file found"},
	} {
		t.Run("leaves config alone: "+tc.name, func(t *testing.T) {
			site := t.TempDir()
			if tc.file != "" {
				writeFile(t, filepath.Join(site, tc.file), tc.text)
			}
			res := run(t, "convert", "--site", site, siteFile)
			if res.Err != nil {
				t.Fatalf("convert failed: %v", res.Err)
			}
			if tc.file != "" && readFile(t, filepath.Join(site, tc.file)) != tc.text {
				t.Errorf("%s was changed", tc.file)
			}
			if !strings.Contains(readFile(t, filepath.Join(site, post)), "\nurl: /2020/hello-world/\n") {
				t.Errorf("post lost url: though the config was not changed")
			}
			if !strings.Contains(res.Stdout, tc.reason) || !strings.Contains(res.Stdout, "posts = \"/:year/:contentbasename/\"") &&
				!strings.Contains(res.Stdout, "posts: \"/:year/:contentbasename/\"") {
				t.Errorf("report does not explain %q or show the block:\n%s", tc.reason, res.Stdout)
			}
		})
	}
}

func TestCheckReportsURLCoverage(t *testing.T) {
	res := run(t, "check", "--site", t.TempDir(), siteFile)
	if res.Err != nil {
		t.Fatalf("check failed: %v", res.Err)
	}
	for _, want := range []string{
		"old URLs 22: page 8, alias 1, redirect 9, draft 1, missing 3",
		"example missing author /author/jane-doe/",
	} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("check output lacks %q:\n%s", want, res.Stdout)
		}
	}
	if strings.Contains(res.Stdout, "example page post /2020/hello-world/") {
		t.Errorf("check listed a covered URL without -v 2")
	}
}

// buildSite converts the example into a new Hugo site and writes a stand-in
// for what Hugo would build from it, so the test needs no Hugo.
func buildSite(t *testing.T) (site string) {
	t.Helper()
	site = t.TempDir()
	res := run(t, "convert", "--site", site, siteFile)
	if res.Err != nil {
		t.Fatalf("convert failed: %v", res.Err)
	}
	for _, dir := range []string{
		"", "2020/hello-world", "2019/old-post-undashed", "about", "about/team", "tags", "tags/go",
		"categories", "categories/news", "2020", "2020/01", "2019", "2019/05",
	} {
		addPage(t, site, dir, "<html><head></head><body>page</body></html>")
	}
	addPage(t, site, "2019/oldpostundashed",
		`<html><head><meta http-equiv="refresh" content="0; url=https://example.test/2019/old-post-undashed/"></head></html>`)
	writeFile(t, filepath.Join(site, "public", "index.xml"), "<rss/>")
	return site
}

func addPage(t *testing.T, site, dir, text string) {
	t.Helper()
	path := filepath.Join(site, "public", dir)
	err := os.MkdirAll(path, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(path, "index.html"), text)
}

func TestRedirects(t *testing.T) {
	site := buildSite(t)
	list := filepath.Join(site, ".valjean", "redirect-list.tsv")

	res := run(t, "redirects", "check", "--site", site, siteFile)
	if !errors.Is(res.Err, valjean.ErrReadingList) || res.ExitCode == 0 {
		t.Errorf("check without a list: err = %v, exit %d; want ErrReadingList", res.Err, res.ExitCode)
	}
	res = run(t, "redirects", "build", "--dry-run", "--site", site, siteFile)
	if res.Err != nil {
		t.Fatalf("build --dry-run failed: %v", res.Err)
	}
	_, err := os.Stat(list)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("build --dry-run wrote the list: %v", err)
	}
	res = run(t, "redirects", "build", "--site", site, siteFile)
	if res.Err != nil {
		t.Fatalf("build failed: %v", res.Err)
	}
	text := readFile(t, list)
	for _, want := range []string{
		"/2019/oldpostundashed\t/2019/old-post-undashed/\n", // alias page
		"/2020/01/02/\t/2020/01/\n",                         // day archive
		"/2020/hello-world/feed/\t/2020/hello-world/\n",     // comment feed
		"/blog/Hello.aspx\t/2020/hello-world/\n",            // original case, from the site file's TSV
		"/category/news/\t/categories/news/\n",              // term
		"/legacy/team.html\t/about/team/\n",                 // no slash after a file name
		"/old-about/\t/about/\n",                            // the site file's exact redirect
	} {
		if !strings.Contains(text, "\n"+want) {
			t.Errorf("list lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"dump-only", "draft-post", "team.html/", "\n/about/\t"} {
		if strings.Contains(text, not) {
			t.Errorf("list has %q:\n%s", not, text)
		}
	}

	res = run(t, "redirects", "check", "--site", site, siteFile)
	if res.Err != nil || res.Stdout != "" {
		t.Errorf("check of a fresh list: err = %v, stdout %q; want silence", res.Err, res.Stdout)
	}
	writeFile(t, list, strings.Replace(text, "/old-about/\t/about/\n", "", 1))
	res = run(t, "redirects", "check", "--site", site, siteFile)
	if !errors.Is(res.Err, oldurls.ErrStaleList) || res.ExitCode == 0 || !strings.Contains(res.Stdout, "missing /old-about/ -> /about/") {
		t.Errorf("check of a stale list: err = %v, exit %d, stdout:\n%s", res.Err, res.ExitCode, res.Stdout)
	}
	writeFile(t, list, text)

	urls := filepath.Join(t.TempDir(), "logged.tsv")
	good := "hits\told_url\tnew_path\n" +
		"9\thttp://example.test/?p=1\t/2020/hello-world/\n" +
		"3\t/blog/Hello.aspx?utm=x\t/2020/hello-world/\n"
	replay := []string{"redirects", "replay", "--site", site, "--urls", urls, "--old", "old_url", "--new", "new_path", siteFile}
	writeFile(t, urls, good)
	res = run(t, replay...)
	if res.Err != nil || res.Stdout != "" {
		t.Errorf("replay: err = %v, stdout %q; want silence", res.Err, res.Stdout)
	}
	// Post 6 was converted as a draft, so its shortlink must lead nowhere.
	writeFile(t, urls, good+"1\t/?p=6\t/2021/dump-only/\n")
	res = run(t, replay...)
	if !errors.Is(res.Err, oldurls.ErrReplayMisses) || res.ExitCode == 0 || !strings.Contains(res.Stdout, "/?p=6 lands nowhere, want /2021/dump-only/") {
		t.Errorf("replay with a miss: err = %v, exit %d, stdout:\n%s", res.Err, res.ExitCode, res.Stdout)
	}
	writeFile(t, urls, "a\tb\n/x/\t/y/\n")
	res = run(t, replay...)
	if !errors.Is(res.Err, valjean.ErrNoSuchColumn) {
		t.Errorf("replay without the columns: err = %v, want ErrNoSuchColumn", res.Err)
	}
}

func TestServices(t *testing.T) {
	cf := cloudflaretest.New(t, "example.test")
	cf.Site = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.test/new"+r.URL.Path, http.StatusMovedPermanently)
	})
	real := http.DefaultTransport
	http.DefaultTransport = cf
	t.Cleanup(func() { http.DefaultTransport = real })
	t.Setenv("CLOUDFLARE_API_TOKEN", cloudflaretest.Token)
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "")

	dir := t.TempDir()
	config := filepath.Join(dir, "services.json")
	list := filepath.Join(dir, "list.tsv")
	writeFile(t, list, "source\ttarget\n/a/\t/new/a/\n/b/\t/new/b/\n")
	writeFile(t, config, `{
		"domain": "example.test",
		"bulk_redirects": {"list": "old_urls", "file": "list.tsv", "live_checks": ["^/b"]},
		"wildcard_redirects": [{"ref": "c", "description": "Old c", "path": "/c/*", "target": "/new/c/x", "live_check": "/c/x"}]
	}`)

	res := run(t, "services", "plan", config)
	if res.Err != nil || !strings.Contains(res.Stdout, "add redirect list old_urls (Old URLs of example.test): 2 new") {
		t.Errorf("plan: err = %v, stdout:\n%s", res.Err, res.Stdout)
	}
	res = run(t, "services", "apply", "--dry-run", config)
	if res.Err != nil || !strings.Contains(res.Stdout, "nothing changed") || len(cf.Writes()) != 0 {
		t.Errorf("apply --dry-run: err = %v, writes %q, stdout:\n%s", res.Err, cf.Writes(), res.Stdout)
	}
	res = run(t, "services", "check", config)
	if !errors.Is(res.Err, services.ErrDiffers) || res.ExitCode == 0 {
		t.Errorf("check before apply: err = %v, exit %d", res.Err, res.ExitCode)
	}
	res = run(t, "services", "apply", config)
	if res.Err != nil || strings.Count(res.Stdout, "done: ") != 3 {
		t.Errorf("apply: err = %v, stdout:\n%s", res.Err, res.Stdout)
	}
	res = run(t, "services", "check", config)
	if res.Err != nil || res.Stdout != "" {
		t.Errorf("check after apply: err = %v, stdout %q; want silence", res.Err, res.Stdout)
	}
	writeFile(t, list, "source\ttarget\n/a/\t/new/a/\n/b/\t/other/\n")
	res = run(t, "services", "check", config)
	if !errors.Is(res.Err, services.ErrDiffers) || !strings.Contains(res.Stdout, "~ example.test/b/ -> https://example.test/other/ (live: https://example.test/new/b/)") {
		t.Errorf("check of a changed list: err = %v, stdout:\n%s", res.Err, res.Stdout)
	}
}
