package migrate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
)

func TestDownloadMedia(t *testing.T) {
	var agents []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agents = append(agents, r.UserAgent())
		switch r.URL.Path {
		case "/wp-content/uploads/a.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNGDATA"))
		case "/wp-content/uploads/page.png":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html>not found, but 200</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	site := &SitePlan{Spec: &sitespec.Spec{Key: "s", Domains: []string{srv.Listener.Addr().String()}}}
	refs := []*MediaRef{
		{Path: "/wp-content/uploads/a.png", State: MediaDownload, Sites: []*SitePlan{site}},
		{Path: "/wp-content/uploads/gone.png", State: MediaDownload, Sites: []*SitePlan{site}},
		{Path: "/wp-content/uploads/page.png", State: MediaDownload, Sites: []*SitePlan{site}},
	}
	dir := t.TempDir()
	plan := &Plan{
		SiteDir:    dt.DirPath(dir),
		Settings:   Settings{StaticDir: "static", UserAgent: "valjean-test", Throttle: time.Millisecond},
		Sites:      []*SitePlan{site},
		Media:      refs,
		httpClient: srv.Client(),
	}
	var progress int
	err := plan.fetchMedia(context.Background(), func(*MediaRef, int, int) { progress++ })
	if err != nil {
		t.Fatalf("fetchMedia() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "static/wp-content/uploads/a.png"))
	if err != nil || string(data) != "PNGDATA" {
		t.Errorf("downloaded file = %q, %v", data, err)
	}
	if refs[0].State != MediaDownloaded {
		t.Errorf("a.png state = %s", refs[0].State)
	}
	if refs[1].State != MediaMissing || !strings.Contains(refs[1].Reason, "HTTP 404") {
		t.Errorf("gone.png = %s (%s), want missing with HTTP 404", refs[1].State, refs[1].Reason)
	}
	if refs[2].State != MediaMissing || !strings.Contains(refs[2].Reason, "HTML page") {
		t.Errorf("page.png = %s (%s), want missing as an HTML page", refs[2].State, refs[2].Reason)
	}
	if _, err := os.Stat(filepath.Join(dir, "static/wp-content/uploads/page.png")); err == nil {
		t.Errorf("an HTML page was saved as an image")
	}
	if progress != 3 {
		t.Errorf("progress called %d times, want 3", progress)
	}
	for _, a := range agents {
		if a != "valjean-test" {
			t.Errorf("User-Agent = %q", a)
		}
	}
}

func TestThrottleStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := sleep(ctx, time.Hour)
	if err == nil {
		t.Fatal("sleep() ignored a cancelled context")
	}
}

func TestResizedCopyFallsBackToOriginal(t *testing.T) {
	var fetched []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched = append(fetched, r.URL.Path)
		if r.URL.Path == "/wp-content/uploads/b.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("ORIGINAL"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	root := t.TempDir()
	docroot := filepath.Join(root, "docroot")
	err := os.MkdirAll(filepath.Join(docroot, "wp-content/uploads"), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(filepath.Join(docroot, "wp-content/uploads/a-scaled.jpg"), []byte("SCALED"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	spec := &sitespec.Spec{
		Key:      "s",
		Domains:  []string{srv.Listener.Addr().String()},
		Filepath: dt.Filepath(filepath.Join(root, "site.yaml")),
	}
	spec.Sources.Docroot = "docroot"
	site := &SitePlan{Spec: spec}
	local := &MediaRef{Path: "/wp-content/uploads/a-300x200.jpg", Sites: []*SitePlan{site}}
	remote := &MediaRef{Path: "/wp-content/uploads/b-150x150.png", Sites: []*SitePlan{site}}
	page := &Page{Body: `<img src="/wp-content/uploads/a-300x200.jpg"> <img src="/wp-content/uploads/b-150x150.png">`, frontMatter: newFrontMatter()}
	page.frontMatter.Set("images", []string{"/wp-content/uploads/b-150x150.png"})
	out := filepath.Join(root, "hugo")
	plan := &Plan{
		SiteDir:    dt.DirPath(out),
		Settings:   Settings{StaticDir: "static", UserAgent: "valjean-test", Download: true},
		Sites:      []*SitePlan{site},
		Media:      []*MediaRef{local, remote},
		Pages:      []*Page{page},
		Redirects:  newRedirects(),
		httpClient: srv.Client(),
	}
	err = plan.ResolveMedia()
	if err != nil {
		t.Fatal(err)
	}
	if local.State != MediaLocal || local.Use != "/wp-content/uploads/a-scaled.jpg" {
		t.Errorf("local = %s use %q, want local a-scaled.jpg", local.State, local.Use)
	}
	err = plan.fetchMedia(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	plan.applyOriginals()
	if remote.State != MediaDownloaded || remote.Use != "/wp-content/uploads/b.png" {
		t.Errorf("remote = %s use %q (%s), want downloaded b.png", remote.State, remote.Use, remote.Reason)
	}
	for _, f := range []string{"static/wp-content/uploads/a-scaled.jpg", "static/wp-content/uploads/b.png"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("%s not written: %v", f, err)
		}
	}
	want := `<img src="/wp-content/uploads/a-scaled.jpg"> <img src="/wp-content/uploads/b.png">`
	if page.Body != want {
		t.Errorf("body = %q, want %q", page.Body, want)
	}
	if got := page.frontMatter.Get("images").([]string)[0]; got != "/wp-content/uploads/b.png" {
		t.Errorf("featured image = %q", got)
	}
}

func TestBundleFeatured(t *testing.T) {
	root := t.TempDir()
	static := filepath.Join(root, "static/wp-content/uploads")
	err := os.MkdirAll(static, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(filepath.Join(static, "pic.JPG"), []byte("IMG"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, featured, wantImage string
		wantCover                 bool
	}{
		{FeaturedStatic, "/wp-content/uploads/pic.JPG", "/wp-content/uploads/pic.JPG", false},
		{FeaturedBundle, "/wp-content/uploads/pic.JPG", "cover.jpg", true},
		{FeaturedBundle, "/wp-content/uploads/gone.png", "/wp-content/uploads/gone.png", false},
	} {
		bundle := "content/posts/" + tc.mode + filepath.Base(tc.featured)
		page := &Page{Bundle: bundle, Featured: tc.featured, frontMatter: newFrontMatter()}
		page.frontMatter.Set("images", []string{tc.featured})
		plan := &Plan{SiteDir: dt.DirPath(root), Settings: Settings{StaticDir: "static", FeaturedImage: tc.mode}}
		err = plan.bundleFeatured(page)
		if err != nil {
			t.Fatal(err)
		}
		if got := page.frontMatter.Get("images").([]string)[0]; got != tc.wantImage {
			t.Errorf("%s %s: images = %q, want %q", tc.mode, tc.featured, got, tc.wantImage)
		}
		_, err = os.Stat(filepath.Join(root, bundle, "cover.jpg"))
		if (err == nil) != tc.wantCover {
			t.Errorf("%s %s: cover written = %v, want %v", tc.mode, tc.featured, err == nil, tc.wantCover)
		}
	}
}
