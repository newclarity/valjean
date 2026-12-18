package valjeanpkg_test

import (
	"bytes"
	"errors"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-cfgstore"
	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-cliutil/cliutiltest"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/migrate"
	_ "github.com/newclarity/valjean/valjeanpkg"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var update = flag.Bool("update", false, "rewrite testdata/golden from this run's output")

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
