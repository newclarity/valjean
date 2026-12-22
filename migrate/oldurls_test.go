package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
)

// oldURLsDump has three published posts in one month at two posts a page, a
// private post, and an attachment of each kind of post.
const oldURLsDump = `-- MySQL dump
INSERT INTO wp_options (option_id, option_name, option_value, autoload) VALUES
(1,'home','http://s.test','yes'),(2,'permalink_structure','/%year%/%postname%/','yes'),(3,'posts_per_page','2','yes');
INSERT INTO wp_posts (ID, post_author, post_date, post_date_gmt, post_content, post_title, post_status, post_name, post_parent, guid, post_type) VALUES
(1,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','a','One','publish','one',0,'http://s.test/?p=1','post'),
(2,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','b','Two','publish','two',0,'http://s.test/?p=2','post'),
(3,1,'2020-01-02 00:00:00','2020-01-02 00:00:00','c','Three','publish','three',0,'http://s.test/?p=3','post'),
(4,1,'2020-01-03 00:00:00','2020-01-03 00:00:00','d','Secret','private','secret',0,'http://s.test/?p=4','post'),
(5,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','','Open','inherit','open-pic',1,'http://s.test/wp-content/uploads/open.png','attachment'),
(6,1,'2020-01-03 00:00:00','2020-01-03 00:00:00','','Hidden','inherit','hidden-pic',4,'http://s.test/wp-content/uploads/hidden.png','attachment');
INSERT INTO wp_users (ID, user_login, user_nicename, display_name) VALUES (1,'jane','jane','Jane');
`

func buildOldURLsPlan(t *testing.T) *Plan {
	t.Helper()
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "db.sql"), []byte(oldURLsDump), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(dir, "s.yaml")
	err = os.WriteFile(site, []byte("key: s\ndomains: [s.test]\nsources: {dump: db.sql}\n"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := sitespec.Load(dt.Filepath(site))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(PlanArgs{SiteDir: dt.DirPath(dir), Specs: []*sitespec.Spec{spec}, Settings: DefaultSettings()})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestOldURLs(t *testing.T) {
	plan := buildOldURLsPlan(t)
	var got []string
	for _, u := range plan.OldURLs {
		if strings.Contains(u.Path, "secret") || strings.Contains(u.Path, "2020/01/03") {
			t.Errorf("a private post's URL is listed: %s", u.Path)
		}
		got = append(got, fmt.Sprintf("%s %s", u.Kind, u.Path))
	}
	for _, want := range []string{
		"post /2020/one/", "feed /2020/one/feed/", "date /2020/01/02/", "feed /author/jane/feed/",
		"home /page/2/", "date /2020/page/2/", "date /2020/01/page/2/", "author /author/jane/page/2/",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("old URLs lack %q:\n%s", want, strings.Join(got, "\n"))
		}
	}
	for _, not := range []string{"home /page/3/", "date /2020/01/01/page/2/"} {
		if slices.Contains(got, not) {
			t.Errorf("old URLs have %q, past the last page", not)
		}
	}
}

func TestPrivateParentHidesAttachment(t *testing.T) {
	ids := buildOldURLsPlan(t).Redirects.IDs["s"]
	if ids["5"] != "/wp-content/uploads/open.png" {
		t.Errorf("a published post's attachment goes to %q", ids["5"])
	}
	for _, id := range []string{"4", "6"} {
		if ids[id] != "" {
			t.Errorf("redirects.json sends /?p=%s to %s, which was private", id, ids[id])
		}
	}
}
