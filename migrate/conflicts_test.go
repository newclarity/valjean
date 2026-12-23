package migrate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/sitespec"
)

// conflictsDump has posts that WordPress let share a URL: a page and an
// empty post, two exact copies from a repeated import, and two different
// posts with one slug.
const conflictsDump = `-- MySQL dump
INSERT INTO wp_options (option_id, option_name, option_value, autoload) VALUES
(1,'home','http://c.test','yes'),(2,'permalink_structure','/%postname%/','yes');
INSERT INTO wp_posts (ID, post_author, post_date, post_date_gmt, post_content, post_title, post_status, post_name, post_parent, guid, post_type) VALUES
(1,1,'2020-01-01 00:00:00','2020-01-01 00:00:00','Front','Front Page','publish','test',0,'http://c.test/?page_id=1','page'),
(2,1,'2020-02-01 00:00:00','2020-02-01 00:00:00','','Test','publish','test',0,'http://c.test/?p=2','post'),
(3,1,'2020-03-01 00:00:00','2020-03-01 00:00:00','Same','Copy','publish','copy',0,'http://c.test/?p=3','post'),
(4,1,'2020-03-01 00:00:00','2020-03-01 00:00:00','Same','Copy','publish','copy',0,'http://c.test/?p=4','post'),
(5,1,'2020-04-01 00:00:00','2020-04-01 00:00:00','Old','News','publish','news',0,'http://c.test/?p=5','post'),
(6,1,'2020-05-01 00:00:00','2020-05-01 00:00:00','New','News','publish','news',0,'http://c.test/?p=6','post');
INSERT INTO wp_users (ID, user_login, user_nicename, display_name) VALUES (1,'jane','jane','Jane');
`

func buildConflictsPlan(t *testing.T, items string) *Plan {
	t.Helper()
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "db.sql"), []byte(conflictsDump), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(dir, "c.yaml")
	err = os.WriteFile(site, []byte("key: c\ndomains: [c.test]\nsources: {dump: db.sql}\n"+items), 0o644)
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

func pagePaths(plan *Plan) map[int]string {
	paths := map[int]string{}
	for _, pg := range plan.Pages {
		paths[pg.ID] = pg.Path
	}
	return paths
}

func TestURLConflictsSettledAsWordPressDid(t *testing.T) {
	plan := buildConflictsPlan(t, "")
	if plan.HasFatal() {
		t.Fatalf("plan has fatal problems: %v", plan.Problems)
	}
	want := map[int]string{1: "/test/", 2: "/test-2/", 3: "/copy/", 5: "/news-2/", 6: "/news/"}
	got := pagePaths(plan)
	for id, path := range want {
		if got[id] != path {
			t.Errorf("post %d at %q, want %q", id, got[id], path)
		}
	}
	if _, ok := got[4]; ok {
		t.Errorf("exact copy 4 was converted at %q, want it skipped", got[4])
	}
	ids := plan.Redirects.IDs["c"]
	if ids["4"] != "/copy/" || ids["2"] != "/test-2/" {
		t.Errorf("?p= redirects: 4 -> %q, 2 -> %q; want /copy/ and /test-2/", ids["4"], ids["2"])
	}
	byID := map[int]URLConflict{}
	for _, c := range plan.URLConflicts {
		byID[c.ID] = c
	}
	if len(byID) != 6 {
		t.Errorf("conflicts = %d, want all 6 posts", len(byID))
	}
	if !byID[2].Moved || !byID[5].Moved || !byID[4].Skipped || byID[1].Moved || byID[6].Moved {
		t.Errorf("conflicts = %+v", plan.URLConflicts)
	}
}

func TestURLConflictItemsPickByID(t *testing.T) {
	plan := buildConflictsPlan(t, "items:\n  - {id: 2, url: /test-post/}\n  - {id: 5, action: skip}\n")
	got := pagePaths(plan)
	if got[1] != "/test/" || got[2] != "/test-post/" || got[6] != "/news/" {
		t.Errorf("paths = %v", got)
	}
	if _, ok := got[5]; ok {
		t.Error("post 5 converted, want it skipped by its item")
	}
	for _, c := range plan.URLConflicts {
		if c.ID != 3 && c.ID != 4 {
			t.Errorf("conflict reported for %d, which an item settled", c.ID)
		}
	}
}

func TestURLConflictWithItemURLStaysFatal(t *testing.T) {
	plan := buildConflictsPlan(t, "items:\n  - {id: 2, url: /news/}\n")
	if !plan.HasFatal() {
		t.Error("an item's url clashing with another post did not stop the plan")
	}
}
