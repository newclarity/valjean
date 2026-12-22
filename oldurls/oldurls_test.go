package oldurls

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
)

const page = "<!DOCTYPE html><html><head><title>A page</title></head><body>Text</body></html>"

func stub(to string) string {
	return `<!DOCTYPE html><html><head><title>x</title><meta name="robots" content="noindex">` +
		`<meta http-equiv="refresh" content="0; url=https://example.test` + to + `"></head></html>`
}

// testFiles is a small built site: posts, a term with a permanent page, a
// post alias, and the redirect pages Hugo and a theme write.
var testFiles = map[string]string{
	"index.html":                         page,
	"index.xml":                          "<rss/>",
	"404.html":                           page,
	"about/index.html":                   page,
	"2020/hello-world/index.html":        page,
	"2020/01/index.html":                 page,
	"2020/index.html":                    page,
	"2021/second-post/index.html":        page,
	"2021/Mixed-Case/index.html":         page,
	"2020/hello/index.html":              stub("/2020/hello-world/#top"),
	"tags/index.html":                    page,
	"tags/go/index.html":                 stub("/archive/tags/go/"),
	"tags/new/index.html":                page,
	"archive/tags/go/index.html":         page,
	"archive/tags/new/index.html":        stub("/tags/new/"),
	"tags/new/page/1/index.html":         stub("/tags/new/"),
	"loop-a/index.html":                  stub("/loop-b/"),
	"loop-b/index.html":                  stub("/loop-a/"),
	"wp-content/uploads/2020/pic.png":    "png",
	"legacy/notes.txt":                   "notes",
	"2020/talks-about-refresh/a.html":    `<html><head></head><body><meta http-equiv="refresh" content="0; url=/about/"></body></html>`,
	"2020/minified-alias/index.html":     `<!doctype html><html><head><meta http-equiv=refresh content="0; url=https://example.test/about/"></head></html>`,
	"2019/a-post-with-dashes/index.html": page,
}

func testResolver(t *testing.T, edit func(*Args)) *Resolver {
	t.Helper()
	dir := t.TempDir()
	for name, text := range testFiles {
		fp := filepath.Join(dir, filepath.FromSlash(name))
		err := os.MkdirAll(filepath.Dir(fp), 0o755)
		if err != nil {
			t.Fatal(err)
		}
		err = os.WriteFile(fp, []byte(text), 0o644)
		if err != nil {
			t.Fatal(err)
		}
	}
	build, err := OpenBuild(dt.DirPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	args := Args{
		Build: build,
		Exact: map[string]string{
			"/chain/":       "/chain-2/",
			"/chain-2/":     "/2020/hello/",
			"/self/":        "/self/",
			"/gone/":        "/no-such-page/",
			"/elsewhere/":   "https://other.example/x?a=1",
			"/category/go/": "/tags/go/",
			"/pic/":         "/wp-content/uploads/2020/pic.png",
			"/about/":       "/2020/hello-world/",
		},
		Rules: []Rule{
			{From: "/blog(/.*)", To: "/$1"},
			{From: "/Old.aspx", To: "/about/"},
			{From: "/round/", To: "/round/trip/"},
		},
		TermPages: map[string]string{"tags": "/archive/tags/"},
	}
	if edit != nil {
		edit(&args)
	}
	r, err := New(args)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestResolve(t *testing.T) {
	r := testResolver(t, nil)
	for _, tt := range []struct{ name, old, want string }{
		{"chain ends on the final page", "/chain/", "/2020/hello-world/#top"},
		{"no trailing slash", "/chain", "/2020/hello-world/#top"},
		{"served page", "/2021/second-post/", ""},
		{"self redirect", "/self/", ""},
		{"target not in the build", "/gone/", ""},
		{"loop between alias pages", "/loop-a/", ""},
		{"loop between rules", "/round/", ""},
		{"another site", "/elsewhere/", "https://other.example/x?a=1"},
		{"media file", "/pic/", "/wp-content/uploads/2020/pic.png"},
		{"minified alias page", "/2020/minified-alias/", "/about/"},
		{"other case", "/2021/SECOND-Post/", "/2021/second-post/"},
		{"page with capitals", "/2021/mixed-case", "/2021/Mixed-Case/"},
		{"squeezed slug", "/2019/apostwithdashes/", "/2019/a-post-with-dashes/"},
		{"comment feed", "/2021/second-post/feed/", "/2021/second-post/"},
		{"comment page", "/2021/second-post/comment-page-2/", "/2021/second-post/"},
		{"attachment page", "/2021/second-post/photo/", "/2021/second-post/"},
		{"term with a permanent page", "/category/go/", "/archive/tags/go/"},
		{"further page of a term", "/category/go/page/3/", "/archive/tags/go/"},
		{"site feed", "/feed/atom/", "/index.xml"},
		{"comments feed", "/comments/feed/", "/index.xml"},
		{"home pagination", "/page/4/", "/"},
		{"rule", "/blog/2021/second-post/", "/2021/second-post/"},
		{"rule ignores case", "/old.ASPX", "/about/"},
		{"slug without date", "/second-post/", "/2021/second-post/"},
		{"start of a slug", "/a-post-with/", "/2019/a-post-with-dashes/"},
		{"relative link below a post", "/second-post/hello-world/", "/2020/hello-world/"},
		{"day archive goes to its month", "/2020/01/05/", "/2020/01/"},
		{"month archive goes to its year", "/2020/02/", "/2020/"},
		{"day archive page of an empty year", "/1999/01/05/page/2/", ""},
		{"unknown", "/nothing-like-it/", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := r.Resolve(tt.old)
			if got != tt.want {
				t.Errorf("Resolve(%q) = %q, want %q", tt.old, got, tt.want)
			}
		})
	}
}

func TestList(t *testing.T) {
	r := testResolver(t, func(a *Args) {
		a.Skip = []string{`^/wp-`, `\.php$`}
		a.OldPaths = []string{
			"/blog/Second-Post.aspx", "/2021/Second-Post/", "/2021/second-post/",
			"/wp-login.php", "/WP-Admin/", "/caf%C3%A9/", "/a//b/", "/a/../b/", "/nowhere-at-all/", "/",
		}
	})
	res := r.List()
	got := res.List.targets()
	for source, target := range map[string]string{
		"/2021/Second-Post/": "/2021/second-post/",
		"/2021/Second-Post":  "/2021/second-post/",
		"/chain":             "/2020/hello-world/#top",
		"/chain/":            "/2020/hello-world/#top",
		"/2020/hello":        "/2020/hello-world/#top", // Hugo alias page
		"/2020/hello/":       "/2020/hello-world/#top",
		"/Old.aspx":          "/about/", // a rule that is one plain path
		"/old.aspx":          "/about/",
	} {
		if got[source] != target {
			t.Errorf("%s -> %q, want %q", source, got[source], target)
		}
	}
	for _, source := range []string{
		"/", "/about/", "/2021/second-post/", // served, even with an exact redirect
		"/tags/go/", "/archive/tags/new/", "/tags/new/page/1/", // redirect pages that come and go
		"/wp-login.php", "/WP-Admin/", "/caf%C3%A9/", "/a//b/", "/a/../b/",
		"/self/", "/gone/", "/loop-a/", "/nowhere-at-all/", "/Old.aspx/",
	} {
		if got[source] != "" {
			t.Errorf("%s -> %q is listed", source, got[source])
		}
	}
	for source, target := range got {
		path, _, _ := strings.Cut(target, "#")
		if !strings.Contains(path, "://") && !r.build.serves(path) {
			t.Errorf("%s -> %s, which the build does not serve", source, target)
		}
		if got[path] != "" {
			t.Errorf("%s -> %s is a chain", source, target)
		}
	}
	if !slices.IsSortedFunc(res.List, func(a, b Entry) int { return strings.Compare(a.Source, b.Source) }) {
		t.Error("the list is not sorted")
	}
	if string(r.List().List.Encode()) != string(res.List.Encode()) {
		t.Error("a second run gives another list")
	}
}

func TestParseList(t *testing.T) {
	want := List{{"/a/", "/b/"}, {"/c", "https://other.example/"}}
	got, err := ParseList(want.Encode())
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("ParseList = %v, %v, want %v", got, err, want)
	}
	for name, text := range map[string]string{
		"empty":      "",
		"no header":  "/a/\t/b/\n",
		"one column": listHeader + "\n/a/\n",
		"duplicate":  listHeader + "\n/a/\t/b/\n/a/\t/c/\n",
	} {
		_, err = ParseList([]byte(text))
		if !errors.Is(err, ErrInvalidList) {
			t.Errorf("%s: err = %v, want ErrInvalidList", name, err)
		}
	}
}

func TestDiff(t *testing.T) {
	have := List{{"/a/", "/x/"}, {"/b/", "/x/"}, {"/d/", "/x/"}}
	want := List{{"/a/", "/x/"}, {"/b/", "/y/"}, {"/c/", "/z/"}}
	got := have.Diff(want)
	wantLines := []string{
		"changed /b/ -> /y/ (the list has /x/)",
		"missing /c/ -> /z/",
		"extra /d/ -> /x/",
	}
	if !slices.Equal(got, wantLines) {
		t.Errorf("Diff = %q, want %q", got, wantLines)
	}
	got = want.Diff(want)
	if len(got) != 0 {
		t.Errorf("a list differs from itself: %q", got)
	}
}

func TestReplay(t *testing.T) {
	r := testResolver(t, func(a *Args) { a.Skip = []string{`^/wp-`} })
	list := r.List().List
	ids := map[string]string{"7": "/2020/hello/", "8": "/no-such-page/"}
	for _, tt := range []struct {
		name string
		req  Request
		got  string
		miss bool
	}{
		{"listed", Request{Path: "/chain/", Want: "/2020/hello-world/"}, "", false},
		{"served", Request{Path: "/about", Want: "/about/"}, "", false},
		{"expected target has moved too", Request{Path: "/chain/", Want: "/2020/hello/"}, "", false},
		{"wrong target", Request{Path: "/chain/", Want: "/about/"}, "/2020/hello-world/#top", true},
		{"not listed", Request{Path: "/Second-Post", Want: "/2021/second-post/"}, "", true},
		{"nothing there", Request{Path: "/nothing-like-it/", Want: "/nothing-like-it/"}, "", true},
		{"encoded, so only a 404 page can redirect it", Request{Path: "/blog/2021/second%2Dpost/", Want: "/2021/second-post/"}, "", false},
		{"shortlink", Request{Path: "/", Query: "p=7", Want: "/2020/hello-world/", IDs: ids}, "", false},
		{"shortlink to a missing page", Request{Path: "/", Query: "p=8", Want: "/", IDs: ids}, "", true},
		{"unknown shortlink", Request{Path: "/", Query: "page_id=9", Want: "/", IDs: ids}, "", true},
		{"skipped", Request{Path: "/wp-login.php", Want: "/about/"}, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res := r.Replay(list, []Request{tt.req})
			missed := len(res.Misses) == 1
			if missed != tt.miss {
				t.Fatalf("missed = %v (%+v), want %v", missed, res.Misses, tt.miss)
			}
			if tt.miss && res.Misses[0].Got != tt.got {
				t.Errorf("landed on %q, want %q", res.Misses[0].Got, tt.got)
			}
		})
	}
}

func TestBadInput(t *testing.T) {
	_, err := OpenBuild(dt.DirPath(t.TempDir()))
	if !errors.Is(err, ErrEmptyBuild) {
		t.Errorf("empty build: err = %v, want ErrEmptyBuild", err)
	}
	_, err = New(Args{Build: &Build{}, Rules: []Rule{{From: "/a(?!b)", To: "/"}}, Skip: []string{"("}})
	if !errors.Is(err, ErrInvalidRule) || !errors.Is(err, ErrInvalidSkipPattern) {
		t.Errorf("err = %v, want both bad patterns named", err)
	}
}
