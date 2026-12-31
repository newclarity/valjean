package wpsrc

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mikeschinkel/go-dt"
)

const fixtureDir = "../testdata/example/"

func TestLoadDumpDetectsPrefix(t *testing.T) {
	site, prefix, err := LoadDump(LoadDumpArgs{Filepath: fixtureDir + "db.sql"})
	if err != nil {
		t.Fatalf("LoadDump() error = %v", err)
	}
	if prefix != "wp_" {
		t.Errorf("prefix = %q, want wp_", prefix)
	}
	if got := site.Options[HomeOption]; got != "http://example.test" {
		t.Errorf("home = %q", got)
	}
	// The fixture's revision (ID 11) is dropped as it is read.
	if len(site.Posts) != 7 || site.Posts[11] != nil {
		t.Errorf("posts = %d (revision kept: %v), want 7", len(site.Posts), site.Posts[11] != nil)
	}
}

// TestLoadDumpGzip reads a gzip-compressed copy of the fixture, named .sql
// as some backup tools name them.
func TestLoadDumpGzip(t *testing.T) {
	plain, err := os.ReadFile(string(fixtureDir + "db.sql"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err = zw.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	fp := filepath.Join(t.TempDir(), "db.sql")
	if err = os.WriteFile(fp, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	site, prefix, err := LoadDump(LoadDumpArgs{Filepath: dt.Filepath(fp)})
	if err != nil {
		t.Fatalf("LoadDump() error = %v", err)
	}
	if prefix != "wp_" || len(site.Posts) != 7 {
		t.Errorf("prefix = %q, posts = %d; want wp_ and 7", prefix, len(site.Posts))
	}
}

// TestLoadDumpArchives reads the fixture from archives that hold other files
// too, and refuses one with no dump in it or several.
func TestLoadDumpArchives(t *testing.T) {
	plain, err := os.ReadFile(string(fixtureDir + "db.sql"))
	if err != nil {
		t.Fatal(err)
	}
	others := []string{"readme.txt", "__MACOSX/._db.sql"}
	tests := []struct {
		name  string
		files []string
		want  error
	}{
		{"one dump", append([]string{"backup/DB.SQL"}, others...), nil},
		{"no dump", others, ErrNoSQLFile},
		{"two dumps", append([]string{"a.sql", "b.sql"}, others...), ErrManySQLFiles},
	}
	for _, tt := range tests {
		for kind, archive := range map[string]func(*testing.T, []string, []byte) []byte{"zip": zipOf, "tar.gz": tarOf} {
			t.Run(tt.name+" "+kind, func(t *testing.T) {
				fp := filepath.Join(t.TempDir(), "backup."+kind)
				if err := os.WriteFile(fp, archive(t, tt.files, plain), 0o644); err != nil {
					t.Fatal(err)
				}
				site, _, err := LoadDump(LoadDumpArgs{Filepath: dt.Filepath(fp)})
				if !errors.Is(err, tt.want) {
					t.Fatalf("LoadDump() error = %v, want %v", err, tt.want)
				}
				if err == nil && len(site.Posts) != 7 {
					t.Errorf("posts = %d, want 7", len(site.Posts))
				}
			})
		}
	}
}

func zipOf(t *testing.T, names []string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tarOf(t *testing.T, names []string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, name := range names {
		err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data))})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gw.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLoadDumpWrongPrefix(t *testing.T) {
	_, _, err := LoadDump(LoadDumpArgs{Filepath: fixtureDir + "db.sql", TablePrefix: "nope_"})
	if err == nil {
		t.Fatal("LoadDump() with a missing prefix succeeded")
	}
}

func TestLoadMergesWXRAndDump(t *testing.T) {
	result, err := Load(LoadArgs{WXR: fixtureDir + "export.xml", Dump: fixtureDir + "db.sql"})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	site := result.Site
	if result.OnlyInWXR != 0 {
		t.Errorf("OnlyInWXR = %d, want 0", result.OnlyInWXR)
	}
	if site.Posts[6] == nil || site.Posts[6].Title != "Dump Only" {
		t.Errorf("post only in the dump is missing")
	}
	hello := site.Posts[1]
	if hello.Link != "http://example.test/2020/hello-world/" {
		t.Errorf("Link not filled from the WXR: %q", hello.Link)
	}
	if got := site.Posts[10].AttachmentURL; got != "http://example.test/wp-content/uploads/2020/01/pic.png" {
		t.Errorf("AttachmentURL = %q", got)
	}
	if got := hello.MetaValue("_thumbnail_id"); got != "10" {
		t.Errorf("_thumbnail_id = %q", got)
	}
	for _, term := range hello.Terms {
		if term.Slug == "" {
			t.Errorf("relationship to a deleted term was kept: %+v", hello.Terms)
		}
	}
	if len(hello.Terms) != 2 {
		t.Errorf("terms = %+v, want news and go", hello.Terms)
	}
	if len(hello.Comments) != 3 {
		t.Errorf("comments = %d, want 3 (approval is the converter's call)", len(hello.Comments))
	}
}

func TestLoadWXROnly(t *testing.T) {
	result, err := Load(LoadArgs{WXR: fixtureDir + "export.xml"})
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if result.Site.Posts[6] != nil {
		t.Errorf("WXR-only load has the dump-only post")
	}
	if result.Site.Posts[1].Content == "" {
		t.Errorf("content not read from the WXR")
	}
}

func TestLoadNeedsASource(t *testing.T) {
	_, err := Load(LoadArgs{})
	if err == nil {
		t.Fatal("Load() with no sources succeeded")
	}
}

func TestLoadWXRMissingFile(t *testing.T) {
	_, err := LoadWXR(dt.Filepath(fixtureDir + "missing.xml"))
	if !errors.Is(err, ErrReadingWXR) {
		t.Errorf("error = %v, want ErrReadingWXR", err)
	}
}

func TestLoadDumpAuthors(t *testing.T) {
	site, _, err := LoadDump(LoadDumpArgs{Filepath: fixtureDir + "db.sql"})
	if err != nil {
		t.Fatalf("LoadDump() error = %v", err)
	}
	if got := site.Authors[site.Posts[1].Author]; got != "jane-doe" {
		t.Errorf("author of post 1 = %q, want jane-doe", got)
	}
}

func TestUsersTableOfSubsite(t *testing.T) {
	sql := "INSERT INTO `wp_users` VALUES (7,'bob','x','bob-smith','b@example.test','','2018-01-01 00:00:00','',0,'Bob');\n"
	dump, err := parseSQLDump([]byte(sql), isWPTable)
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"wp_", "wp_2_"} {
		site := NewSite()
		addDumpAuthors(site, usersTableOf(dump, prefix))
		if site.Authors[7] != "bob-smith" {
			t.Errorf("prefix %s: authors = %v", prefix, site.Authors)
		}
	}
	if usersTableOf(dump, "other_") != nil {
		t.Errorf("found a users table for an unrelated prefix")
	}
}

func TestWXRAuthors(t *testing.T) {
	doc := []byte(`<?xml version="1.0"?>
<rss xmlns:wp="http://wordpress.org/export/1.2/" xmlns:dc="http://purl.org/dc/elements/1.1/"><channel>
<wp:author><wp:author_id>7</wp:author_id><wp:author_login>Jane.Doe</wp:author_login><wp:author_display_name>Jane Doe</wp:author_display_name></wp:author>
<item><title>A</title><dc:creator>Jane.Doe</dc:creator><wp:post_id>1</wp:post_id><wp:post_type>post</wp:post_type></item>
</channel></rss>`)
	fp := dt.Filepath(filepath.Join(t.TempDir(), "x.xml"))
	if err := os.WriteFile(string(fp), doc, 0o644); err != nil {
		t.Fatal(err)
	}
	site, err := LoadWXR(fp)
	if err != nil {
		t.Fatal(err)
	}
	if site.Posts[1].Author != 7 || site.Authors[7] != "jane-doe" || site.AuthorNames[7] != "Jane Doe" {
		t.Errorf("author %d, nicename %q, name %q", site.Posts[1].Author, site.Authors[7], site.AuthorNames[7])
	}
}
