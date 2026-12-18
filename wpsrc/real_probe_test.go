package wpsrc

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mikeschinkel/go-dt"
)

// TestLoadRealBackups loads every <dir>/export.xml + <dir>/db.sql pair under
// $VALJEAN_BACKUPS, for checking the loaders against real sites by hand.
// $VALJEAN_PREFIX_<dir> overrides a dir's table prefix (dots become _).
func TestLoadRealBackups(t *testing.T) {
	root := os.Getenv("VALJEAN_BACKUPS")
	if root == "" {
		t.Skip("set VALJEAN_BACKUPS to run")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		args := LoadArgs{
			WXR:         dt.Filepath(filepath.Join(dir, "export.xml")),
			Dump:        dt.Filepath(filepath.Join(dir, "db.sql")),
			TablePrefix: os.Getenv("VALJEAN_PREFIX_" + filepath.Base(dir)),
		}
		r, err := Load(args)
		if err != nil {
			t.Errorf("%s: %v", e.Name(), err)
			continue
		}
		counts := map[string]int{}
		for _, p := range r.Site.Posts {
			counts[p.Type+"/"+p.Status]++
		}
		t.Logf("%s: prefix=%s onlyInWXR=%d onlyInDump=%d post/publish=%d page/publish=%d",
			e.Name(), r.TablePrefix, r.OnlyInWXR, r.OnlyInDump, counts["post/publish"], counts["page/publish"])
	}
}
