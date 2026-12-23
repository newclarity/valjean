package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
)

// multiDump holds a subdirectory multisite network (wp_ and wp_2_), a
// network site with no home URL (wp_3_), and a copy of the main site under
// another prefix (old_), as a database shared by two installs has.
const multiDump = `-- MySQL dump
INSERT INTO wp_options (option_id, option_name, option_value, autoload) VALUES (1,'home','http://net.test','yes');
INSERT INTO wp_posts (ID, post_author, post_date, post_date_gmt, post_content, post_title, post_status, post_name, post_parent, guid, post_type) VALUES
(1,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','a','Main','publish','main',0,'http://net.test/?p=1','post');
INSERT INTO wp_2_options (option_id, option_name, option_value, autoload) VALUES (1,'home','http://net.test/Blog/','yes');
INSERT INTO wp_2_posts (ID, post_author, post_date, post_date_gmt, post_content, post_title, post_status, post_name, post_parent, guid, post_type) VALUES
(1,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','b','Sub','publish','sub',0,'http://net.test/blog/?p=1','post'),
(2,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','','About','publish','about',0,'http://net.test/blog/?page_id=2','page');
INSERT INTO wp_3_options (option_id, option_name, option_value, autoload) VALUES (1,'blogname','Broken','yes');
INSERT INTO wp_3_posts (ID, post_author, post_date, post_date_gmt, post_content, post_title, post_status, post_name, post_parent, guid, post_type) VALUES
(1,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','c','X','publish','x',0,'','post');
INSERT INTO old_options (option_id, option_name, option_value, autoload) VALUES (1,'home','http://net.test','yes');
INSERT INTO old_posts (ID, post_author, post_date, post_date_gmt, post_content, post_title, post_status, post_name, post_parent, guid, post_type) VALUES
(1,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','a','Main','publish','main',0,'http://net.test/?p=1','post');
INSERT INTO wp_users (ID, user_login, user_nicename, display_name) VALUES (1,'jane','jane','Jane');
`

func TestStartersOneFilePerSiteInADump(t *testing.T) {
	dir := t.TempDir()
	dump := filepath.Join(dir, "net.sql")
	if err := os.WriteFile(dump, []byte(multiDump), 0o644); err != nil {
		t.Fatal(err)
	}
	var warnings []string
	files, err := Starters(StarterArgs{
		Sources: []dt.Filepath{dt.Filepath(dump)},
		OutDir:  dt.DirPath(dir),
		Warn:    func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) },
	})
	if err != nil {
		t.Fatalf("Starters() error = %v", err)
	}
	got := map[string]*StarterFile{}
	for _, f := range files {
		got[string(f.Filepath.Base())] = f
	}
	want := map[string]struct{ key, prefix string }{
		"net.test.yaml":      {"net-test", "wp_"},
		"net.test-blog.yaml": {"net-test-blog", "wp_2_"},
		"net.test-old.yaml":  {"net-test-old", "old_"},
	}
	if len(got) != len(want) {
		t.Errorf("site files = %v, want %d", keys(got), len(want))
	}
	for name, w := range want {
		f := got[name]
		if f == nil {
			t.Errorf("no %s among %v", name, keys(got))
			continue
		}
		if f.Key != w.key || f.Prefix != w.prefix {
			t.Errorf("%s: key %q prefix %q, want %q and %q", name, f.Key, f.Prefix, w.key, w.prefix)
		}
		if w.prefix != "wp_" && !strings.Contains(f.Text, "table_prefix: "+w.prefix) {
			t.Errorf("%s does not record table_prefix %s:\n%s", name, w.prefix, f.Text)
		}
	}
	if blog := got["net.test-blog.yaml"]; blog != nil && (blog.Posts != 1 || blog.Pages != 1) {
		t.Errorf("blog site: %d posts, %d pages; want 1 and 1", blog.Posts, blog.Pages)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "wp_3_") {
		t.Errorf("warnings = %q, want one about wp_3_", warnings)
	}
}

func keys(m map[string]*StarterFile) (out []string) {
	for k := range m {
		out = append(out, k)
	}
	return out
}
