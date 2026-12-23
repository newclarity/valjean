package valjean

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
)

const conflictsSiteFile = `# My site
key: c
domains: [c.test]
sources: {dump: db.sql}
items:
  - path: /about/
    action: draft
  - id: 9
    url: /old-choice/
`

const conflictsJSON = `{
  "site_file": "c.yaml",
  "posts": [
    {"id": 1, "type": "page", "wordpress_url": "/test/", "wordpress_title": "Front", "title": "Front", "url": "/test/", "action": ""},
    {"id": 2, "type": "post", "wordpress_url": "/test/", "wordpress_title": "Test", "title": "Test post", "url": "/test-post/", "action": ""},
    {"id": 4, "type": "post", "wordpress_url": "/copy/", "wordpress_title": "Copy", "title": "Copy", "url": "", "action": "skip"},
    {"id": 9, "type": "post", "wordpress_url": "/x/", "wordpress_title": "X", "title": "X", "url": "/new-choice/", "action": ""}
  ]
}
`

func TestApplyConflicts(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(site, []byte(conflictsSiteFile), 0o644); err != nil {
		t.Fatal(err)
	}
	conflicts := filepath.Join(dir, "c.url-conflicts.json")
	if err := os.WriteFile(conflicts, []byte(conflictsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := ApplyConflicts(ApplyConflictsArgs{SiteFiles: []string{site}, Writer: cliutil.NewWriter(&cliutil.WriterArgs{IO: dt.NewStdIO(&out, &out), Verbosity: cliutil.LowVerbosity})})
	if err != nil {
		t.Fatalf("ApplyConflicts() error = %v", err)
	}
	if _, err = os.Stat(conflicts); !os.IsNotExist(err) {
		t.Error("the conflicts file is still there after applying it")
	}
	data, _ := os.ReadFile(site)
	if !strings.Contains(string(data), "# My site") {
		t.Errorf("the site file lost its comment:\n%s", data)
	}
	spec, err := sitespec.Load(dt.Filepath(site))
	if err != nil {
		t.Fatalf("site file no longer loads: %v\n%s", err, data)
	}
	if it := spec.Item(0, "/about/"); it == nil || it.Action != sitespec.DraftAction {
		t.Errorf("the existing /about/ item changed: %+v", it)
	}
	if it := spec.Item(1, ""); it == nil || it.URL != "/test/" || it.FrontMatter != nil {
		t.Errorf("item 1 = %+v, want url /test/ and no title change", it)
	}
	if it := spec.Item(2, ""); it == nil || it.URL != "/test-post/" || it.FrontMatter["title"] != "Test post" {
		t.Errorf("item 2 = %+v, want the edited url and title", it)
	}
	if it := spec.Item(4, ""); it == nil || it.Action != sitespec.SkipAction {
		t.Errorf("item 4 = %+v, want skip", it)
	}
	if it := spec.Item(9, ""); it == nil || it.URL != "/new-choice/" {
		t.Errorf("item 9 = %+v, want the existing item replaced", it)
	}
	if n := strings.Count(string(data), "id: 9"); n != 1 {
		t.Errorf("id: 9 appears %d times, want 1", n)
	}
}
