package services

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/services/dns"
	"gopkg.in/yaml.v3"
)

// goodConfig is JSON, which is also YAML.
const goodConfig = `{
  "domain": "example.com",
  "config_dir": "example-site",
  "cloudflare": {"plan": "pro"},
  "bulk_redirects": {"list": "old_urls", "file": "list.tsv", "live_checks": ["^/20"]},
  "wildcard_redirects": [
    {"ref": "feeds", "description": "Old feeds", "path": ["*/feed", "*/feed/*"], "except": ["/feed/"], "target": "/feed/", "same_host": true},
    {"ref": "cars", "description": "Old cars", "path": "/cars/*", "target": "/tags/cars/", "live_check": "/cars/x/"}
  ],
  "remove_redirects": ["boats"]
}`

const goodList = "source\ttarget\n/2020/a/\t/a/\n/b\thttps://other.example/b\n"

func loadConfig(t *testing.T, config, list string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"list.tsv": list} {
		err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg := &Config{}
	dec := yaml.NewDecoder(strings.NewReader(config))
	dec.KnownFields(true)
	err := dec.Decode(cfg)
	if err != nil {
		return nil, err
	}
	return Setup(SetupArgs{Filepath: dt.Filepath(filepath.Join(dir, "site.yaml")), Config: cfg, Catalog: &dns.Catalog{}})
}

func TestLoad(t *testing.T) {
	cfg, err := loadConfig(t, goodConfig, goodList)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host.Provider != "github-pages" || cfg.DNS.Provider != "cloudflare" || cfg.Analytics.Provider != "cloudflare" {
		t.Errorf("default providers = %v, %v, %v", cfg.Host, cfg.DNS, cfg.Analytics)
	}
	settings, err := cfg.settings()
	if err != nil || string(settings) != `{"plan":"pro"}` {
		t.Errorf("cloudflare settings = %s, %v", settings, err)
	}
	if cfg.BulkRedirects.Ref != "old_urls" {
		t.Errorf("ref = %q, want the list's name", cfg.BulkRedirects.Ref)
	}
	want := []Redirect{{"/2020/a/", "/a/"}, {"/b", "https://other.example/b"}}
	if !slices.Equal(cfg.BulkRedirects.Redirects, want) {
		t.Errorf("redirects = %v, want %v", cfg.BulkRedirects.Redirects, want)
	}
	if !slices.Equal(cfg.WildcardRedirects[1].Path, Patterns{"/cars/*"}) {
		t.Errorf("a single path = %v", cfg.WildcardRedirects[1].Path)
	}
}

// Each problem must be reported with the key, or the line, that has it.
func TestLoadProblems(t *testing.T) {
	for _, tt := range []struct {
		name, old, new string
		want           error
		names          string
	}{
		{"missing domain", `"domain": "example.com",`, ``, ErrMissingKey, "domain"},
		{"missing file", `"file": "list.tsv",`, ``, ErrMissingKey, "bulk_redirects.file"},
		{"missing ref", `"ref": "cars",`, ``, ErrMissingKey, "wildcard_redirects[1].ref"},
		{"missing path", `"path": "/cars/*",`, ``, ErrMissingKey, "wildcard_redirects[1].path"},
		{"missing target", `"target": "/tags/cars/",`, ``, ErrMissingKey, "wildcard_redirects[1].target"},
		{"URL for a domain", `"example.com"`, `"https://example.com"`, ErrInvalidValue, "domain"},
		{"secrets outside ~/.config", `"example-site"`, `"../x"`, ErrInvalidValue, "config_dir"},
		{"quote in a path", `"/cars/*"`, `"/cars\"/*"`, ErrInvalidValue, "wildcard_redirects[1].path"},
		{"part of the old path in a target", `"/tags/cars/"`, `"/tags/${1}/"`, ErrInvalidValue, "wildcard_redirects[1].target"},
		{"same_host with a full URL", `"target": "/feed/"`, `"target": "https://example.com/feed/"`, ErrInvalidValue, "same_host"},
		{"two of a ref", `"cars"`, `"feeds"`, ErrInvalidValue, "two redirects"},
		{"kept and removed", `"boats"`, `"cars"`, ErrInvalidValue, "remove_redirects[0]"},
		{"live check that matches nothing", `^/20`, `^/19`, ErrInvalidValue, "^/19"},
		{"bad live check", `^/20`, `(`, ErrInvalidValue, "live_checks"},
		{"unknown host", `"domain"`, `"host": {"provider": "vercel"}, "domain"`, ErrUnknownProvider, "github-pages"},
		{"unknown analytics", `"domain"`, `"analytics": {"provider": "plausible"}, "domain"`, ErrUnknownProvider, "plausible"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(goodConfig, tt.old) {
				t.Fatalf("the config has no %s", tt.old)
			}
			_, err := loadConfig(t, strings.Replace(goodConfig, tt.old, tt.new, 1), goodList)
			if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.names) {
				t.Errorf("err = %v, want %v naming %s", err, tt.want, tt.names)
			}
		})
	}
	_, err := loadConfig(t, `{"domain": "example.com"}`, goodList)
	if !errors.Is(err, ErrMissingKey) || !strings.Contains(err.Error(), "dns") {
		t.Errorf("a config with nothing to set up: err = %v", err)
	}
	cfg, err := loadConfig(t, strings.Replace(goodConfig, `"domain"`, `"dns": {"provider": "vercel"}, "domain"`, 1), goodList)
	if err != nil {
		t.Fatal(err)
	}
	_, err = OpenDNSProvider(cfg, nil)
	if !errors.Is(err, ErrUnknownProvider) {
		t.Errorf("unknown DNS provider: err = %v", err)
	}
}

func TestBadLists(t *testing.T) {
	for name, text := range map[string]string{
		"empty":       "",
		"header only": listHeader + "\n",
		"no header":   "/2020/a/\t/a/\n",
		"one column":  listHeader + "\n/2020/a/\n",
		"twice":       listHeader + "\n/2020/a/\t/a/\n/2020/a/\t/b/\n",
		"to itself":   listHeader + "\n/2020/a/\t/2020/a/\n",
		"query":       listHeader + "\n/2020/a/?x=1\t/a/\n",
		"bad target":  listHeader + "\n/2020/a/\ta/\n",
	} {
		_, err := loadConfig(t, goodConfig, text)
		if !errors.Is(err, ErrInvalidList) {
			t.Errorf("%s: err = %v, want ErrInvalidList", name, err)
		}
	}
}

// The package may become a tool of its own, so nothing in it may import the
// rest of Valjean. The provider pages would go with it, and tests use them.
func TestImports(t *testing.T) {
	const module = "github.com/newclarity/valjean/"
	files := 0
	err := filepath.WalkDir(".", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") {
			return err
		}
		files++
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			name := strings.Trim(imp.Path.Value, `"`)
			if strings.HasSuffix(path, "_test.go") && name == module+"providers" {
				continue
			}
			if strings.HasPrefix(name, module) && !strings.HasPrefix(name+"/", module+"services/") {
				t.Errorf("%s imports %s", path, name)
			}
		}
		return nil
	})
	if err != nil || files < 10 {
		t.Errorf("read %d files, err = %v", files, err)
	}
}

func TestDefaults(t *testing.T) {
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "list.tsv"), []byte(goodList), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Setup(SetupArgs{
		Filepath: dt.Filepath(filepath.Join(dir, "site.yaml")),
		Config:   &Config{BulkRedirects: &BulkRedirects{File: "list.tsv"}},
		Hosts:    []string{"www.example.com", "example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Domain != "example.com" || cfg.ConfigDir != "valjean" || cfg.BulkRedirects.List != "example_com_old_urls" {
		t.Errorf("domain %q, config_dir %q, list %q", cfg.Domain, cfg.ConfigDir, cfg.BulkRedirects.List)
	}
}

// Two domains with one list name would replace each other's redirects.
func TestListName(t *testing.T) {
	long := strings.Repeat("long-name-", 6)
	domains := []string{"a.b.com", "a-b.com", "a--b.com", long + "a.example", long + "b.example"}
	seen := map[string]string{}
	for _, d := range domains {
		name := listName(d)
		if len(name) > maxListName || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
			t.Errorf("listName(%s) = %q, which Cloudflare refuses", d, name)
		}
		if seen[name] != "" {
			t.Errorf("%s and %s share the list name %s", d, seen[name], name)
		}
		seen[name] = d
	}
}
