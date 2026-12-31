package migrate

import (
	"strings"
	"testing"
)

func TestDashSlug(t *testing.T) {
	tests := map[string]string{
		"Hello World":               "hello-world",
		"ASP.NET 2.0 Rocks!":        "aspnet-20-rocks",
		"C# 2.0":                    "c--20",
		"Fish &amp; Chips: A Story": "fish-chips-a-story",
		"Wait... What?":             "wait-what",
		"Déjà vu":                   "dj-vu",
		"  spaced   out  ":          "spaced-out",
		"Under_score/slash—em dash": "under-score-slash-em-dash",
		"!!!":                       "",
	}
	for title, want := range tests {
		got := dashSlug(title)
		if got != want {
			t.Errorf("dashSlug(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestRedash(t *testing.T) {
	tests := []struct {
		path, title, want string
	}{
		{"/2004/welcometotherealworld/", "Welcome to the Real World", "/2004/welcome-to-the-real-world/"},
		{"/2004/WelcomeToTheRealWorld/", "Welcome to the Real World", "/2004/welcome-to-the-real-world/"},
		{"/2004/already-dashed/", "Already Dashed", ""},
		{"/2004/hello/", "Hello", ""},
		{"/2004/different/", "Something Else", ""},
		{"nopath", "No Path", ""},
	}
	for _, tt := range tests {
		got := redash(tt.path, tt.title)
		if got != tt.want {
			t.Errorf("redash(%q, %q) = %q, want %q", tt.path, tt.title, got, tt.want)
		}
	}
}

func TestPathKey(t *testing.T) {
	tests := map[string]string{
		"/About":       "/about/",
		"/about/":      "/about/",
		"/files/a.PDF": "/files/a.pdf",
		"":             "",
		"/2020/x/y":    "/2020/x/y/",
	}
	for in, want := range tests {
		got := pathKey(in)
		if got != want {
			t.Errorf("pathKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitSuffix(t *testing.T) {
	p, s := splitSuffix("/a/b/?x=1#y")
	if p != "/a/b/" || s != "?x=1#y" {
		t.Errorf("splitSuffix() = %q, %q", p, s)
	}
	p, s = splitSuffix("/a/#top")
	if p != "/a/" || s != "#top" {
		t.Errorf("splitSuffix() = %q, %q", p, s)
	}
}

func TestHostsLocalPath(t *testing.T) {
	h := mustHosts(t, "Example.test", "www.other.test")
	tests := map[string]string{
		"http://example.test/a/":      "/a/",
		"https://www.example.test":    "/",
		"//other.test/b?c":            "/b?c",
		"http://example.test:8080/x":  "/x",
		"http://notexample.test/a/":   "",
		"http://example.test.evil/a/": "",
		"/relative/":                  "",
	}
	for in, want := range tests {
		got := h.localPath(in)
		if got != want {
			t.Errorf("localPath(%q) = %q, want %q", in, got, want)
		}
	}
	if got := mustHosts(t).localPath("http://example.test/"); got != "" {
		t.Errorf("empty hosts matched %q", got)
	}
}

func TestWPLocalTime(t *testing.T) {
	tests := []struct {
		gmt, local, want string
	}{
		{"2020-01-02 14:30:00", "2020-01-02 09:30:00", "2020-01-02T09:30:00-05:00"},
		{"2020-07-02 14:30:00", "2020-07-02 16:30:00", "2020-07-02T16:30:00+02:00"},
		{"0000-00-00 00:00:00", "2020-01-02 09:30:00", "2020-01-02T09:30:00Z"},
		// A GMT time no time zone could explain, as some imports leave.
		{"1901-01-01 00:00:00", "2012-02-22 20:56:03", "2012-02-22T20:56:03Z"},
		{"", "", ""},
	}
	for _, tt := range tests {
		got := wpLocalTime(tt.gmt, tt.local)
		if got != tt.want {
			t.Errorf("wpLocalTime(%q, %q) = %q, want %q", tt.gmt, tt.local, got, tt.want)
		}
	}
}

func mustHosts(t *testing.T, domains ...string) *hosts {
	t.Helper()
	h, err := newHosts(domains)
	if err != nil {
		t.Fatalf("newHosts() error = %v", err)
	}
	return h
}

func TestRewriterImageURLs(t *testing.T) {
	p := &planner{
		hosts:   mustHosts(t, "example.test"),
		linkMap: map[string]string{"/old/": "/new/"},
		byPath:  map[string]*planned{},
	}
	rewrite := p.rewriter(nil)
	for in, want := range map[string]string{
		"https://i0.wp.com/example.test/wp-content/uploads/2020/01/pic.png?resize=300%2C200&ssl=1": "/wp-content/uploads/2020/01/pic.png",
		"https://i2.wp.com/www.example.test/wp-content/uploads/a.jpg?w=640":                        "/wp-content/uploads/a.jpg",
		"https://i1.wp.com/other.test/a.jpg?w=640":                                                 "https://i1.wp.com/other.test/a.jpg?w=640",
		"http://example.test/wp-content/uploads/a.pdf?ver=2#page=3":                                "/wp-content/uploads/a.pdf#page=3",
		"http://example.test/2020/x/?utm=1#c":                                                      "/2020/x/?utm=1#c",
		"https://www.example.test/old/#top":                                                        "/new/#top",
		"http://example.test/blog/SearchView.aspx?q=x":                                             "/blog/SearchView.aspx?q=x",
	} {
		if got := rewrite(in); got != want {
			t.Errorf("rewrite(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOriginals(t *testing.T) {
	for in, want := range map[string][]string{
		"/u/pic-300x169.jpg":  {"/u/pic.jpg", "/u/pic-scaled.jpg"},
		"/u/pic-scaled.jpeg":  {"/u/pic.jpeg"},
		"/u/pic.png":          nil,
		"/u/1024x768.png":     nil,
		"/u/a-b-1024x768.PNG": {"/u/a-b.PNG", "/u/a-b-scaled.PNG"},
	} {
		got := originals(in)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("originals(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestBundleDir(t *testing.T) {
	p := &planner{plan: &Plan{Settings: DefaultSettings()}}
	for _, tc := range []struct{ typ, path, want string }{
		{"post", "/2020/hello/", "content/posts/2020/hello"},
		{"page", "/about/team/", "content/pages/about-team"},
		{"product", "/product/mug/", "content/product/mug"},
		{"event", "/events/launch/", "content/event/events-launch"},
	} {
		if got := p.bundleDir(tc.typ, tc.path); got != tc.want {
			t.Errorf("bundleDir(%q, %q) = %q, want %q", tc.typ, tc.path, got, tc.want)
		}
	}
}

func TestNestedPages(t *testing.T) {
	settings := DefaultSettings()
	settings.NestedPages = true
	p := &planner{plan: &Plan{Settings: settings}}
	if got := p.bundleDir("page", "/about/team/"); got != "content/pages/about/team" {
		t.Errorf("nested bundleDir = %q", got)
	}
	p.plan.Pages = []*Page{{Bundle: "content/pages/about"}, {Bundle: "content/pages/about/team"}, {Bundle: "content/pages/aboutx"}}
	p.placeBundles()
	for i, want := range []bool{true, false, false} {
		if p.plan.Pages[i].Branch != want {
			t.Errorf("%s branch = %v, want %v", p.plan.Pages[i].Bundle, p.plan.Pages[i].Branch, want)
		}
	}
	if p.plan.Pages[0].IndexFile() != "_index.md" || p.plan.Pages[1].IndexFile() != "index.md" {
		t.Error("index file names wrong")
	}
}

func TestFlatBundleCollision(t *testing.T) {
	p := &planner{plan: &Plan{Settings: DefaultSettings()}}
	p.plan.Pages = []*Page{{Bundle: "content/pages/about-team"}, {Bundle: "content/pages/about-team"}}
	p.placeBundles()
	if p.plan.Pages[1].Bundle != "content/pages/about-team-2" {
		t.Errorf("second bundle = %q", p.plan.Pages[1].Bundle)
	}
}
