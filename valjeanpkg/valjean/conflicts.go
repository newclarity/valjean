package valjean

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/migrate"
	"github.com/newclarity/valjean/sitespec"
	"gopkg.in/yaml.v3"
)

// SkipChoice is the action that leaves a post out.
const SkipChoice = "skip"

// conflictsAbout heads every conflicts file.
const conflictsAbout = "These posts had the same WordPress URL as another post. " +
	"Valjean settled them the way WordPress did. To change any of them, edit its " +
	"title, url or action (\"skip\" leaves it out), then run: valjean conflicts apply "

// ConflictsFile is the file a site's URL conflicts are written to for the
// user to review: beside its site file, such as example.com.url-conflicts.json.
type ConflictsFile struct {
	About    string             `json:"about"`
	SiteFile string             `json:"site_file"`
	Posts    []ConflictFilePost `json:"posts"`
}

// ConflictFilePost is one post in a conflicts file. Title, URL and Action
// are the user's to edit; the rest says what the post was.
type ConflictFilePost struct {
	ID             int    `json:"id"`
	Type           string `json:"type"`
	WordPressURL   string `json:"wordpress_url"`
	WordPressTitle string `json:"wordpress_title"`
	Title          string `json:"title"`
	URL            string `json:"url"`
	Action         string `json:"action"`
	Why            string `json:"why"`
}

// conflictsPath is where a site file's conflicts go.
func conflictsPath(siteFile dt.Filepath) (fp dt.Filepath) {
	fp = dt.Filepath(strings.TrimSuffix(string(siteFile), string(siteFile.Ext())) + ".url-conflicts.json")
	return fp
}

// ReportURLConflicts writes each site's URL conflicts to its conflicts file,
// unless one is already there, and prints a notice no one can miss. Call it
// last, so the notice ends the output.
func ReportURLConflicts(w cliutil.Writer, plan *migrate.Plan) (err error) {
	var bySite map[string][]migrate.URLConflict
	var fp dt.Filepath
	var exists bool
	var errs []error
	var wrote bool

	bySite = map[string][]migrate.URLConflict{}
	for _, c := range plan.URLConflicts {
		bySite[c.Site] = append(bySite[c.Site], c)
	}
	for _, sp := range plan.Sites {
		list := bySite[sp.Spec.Key]
		if len(list) == 0 {
			continue
		}
		fp = conflictsPath(sp.Spec.Filepath)
		exists, err = fp.Exists()
		if err != nil {
			errs = append(errs, NewErr(ErrWritingConflicts, fp.ErrKV(), err))
			continue
		}
		wrote = false
		if !exists {
			err = writeConflicts(fp, sp.Spec, list)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			wrote = true
		}
		printConflictNotice(w, sp.Spec, list, fp, wrote)
	}
	err = CombineErrs(errs)
	return err
}

func writeConflicts(fp dt.Filepath, spec *sitespec.Spec, list []migrate.URLConflict) (err error) {
	var file ConflictsFile
	var data []byte

	file = ConflictsFile{
		About:    conflictsAbout + string(spec.Filepath.Base()),
		SiteFile: string(spec.Filepath.Base()),
	}
	for _, c := range list {
		post := ConflictFilePost{
			ID:             c.ID,
			Type:           c.Type,
			WordPressURL:   c.WPPath,
			WordPressTitle: c.Title,
			Title:          c.Title,
			URL:            c.Path,
			Why:            c.Why,
		}
		if c.Skipped {
			post.Action = SkipChoice
		}
		file.Posts = append(file.Posts, post)
	}
	data, err = json.MarshalIndent(file, "", "  ")
	if err != nil {
		err = NewErr(ErrWritingConflicts, fp.ErrKV(), err)
		goto end
	}
	err = fp.WriteFile(append(data, '\n'), 0o644)
	if err != nil {
		err = NewErr(ErrWritingConflicts, fp.ErrKV(), err)
	}
end:
	return err
}

// printConflictNotice prints a framed notice, so it stands out from the
// rest of the report.
func printConflictNotice(w cliutil.Writer, spec *sitespec.Spec, list []migrate.URLConflict, fp dt.Filepath, wrote bool) {
	var moved, skipped int
	var bar string

	for _, c := range list {
		switch {
		case c.Skipped:
			skipped++
		case c.Moved:
			moved++
		}
	}
	bar = strings.Repeat("!", 72)
	w.Printf("\n%s\n", bar)
	w.Printf("!! ATTENTION: %s of %s had the same URL as another post.\n", countOf(moved+skipped, "post", "posts"), spec.Key)
	w.Printf("!! WordPress showed only one post at each URL. Valjean gave the others\n")
	w.Printf("!! a URL ending in -2 (moved %d) or left out exact copies (skipped %d).\n", moved, skipped)
	for _, c := range list {
		switch {
		case c.Skipped:
			w.Printf("!!   skipped  %d %s %q\n", c.ID, c.WPPath, c.Title)
		case c.Moved:
			w.Printf("!!   moved    %d %s -> %s %q\n", c.ID, c.WPPath, c.Path, c.Title)
		}
	}
	if wrote {
		w.Printf("!! Review them in %s; change a title, url or action\n", fp.Base())
	}
	if !wrote {
		w.Printf("!! Your earlier %s is unchanged; review or edit it\n", fp.Base())
	}
	w.Printf("!! there, then run: valjean conflicts apply %s\n", spec.Filepath.Base())
	w.Printf("%s\n", bar)
}

// countOf is n with the singular or plural noun.
func countOf(n int, one, many string) (s string) {
	s = strconv.Itoa(n) + " " + many
	if n == 1 {
		s = "1 " + one
	}
	return s
}

// ApplyConflictsArgs configures ApplyConflicts.
type ApplyConflictsArgs struct {
	SiteFiles []string
	Writer    cliutil.Writer
}

// ApplyConflicts copies each site's reviewed URL conflicts into its site
// file as items picked by post ID, then removes the conflicts file, whose
// choices the site file now holds.
func ApplyConflicts(args ApplyConflictsArgs) (err error) {
	var errs []error
	var n int

	for _, s := range args.SiteFiles {
		n, err = applyConflicts(dt.Filepath(s))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		args.Writer.Printf("%s: applied %d posts from %s and removed it\n", s, n, conflictsPath(dt.Filepath(s)).Base())
	}
	err = CombineErrs(errs)
	return err
}

func applyConflicts(siteFile dt.Filepath) (n int, err error) {
	var fp dt.Filepath
	var data []byte
	var file ConflictsFile
	var doc yaml.Node
	var items *yaml.Node
	var out bytes.Buffer
	var enc *yaml.Encoder

	fp = conflictsPath(siteFile)
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingConflicts, fp.ErrKV(), err)
		goto end
	}
	err = json.Unmarshal(data, &file)
	if err != nil {
		err = NewErr(ErrReadingConflicts, fp.ErrKV(), err)
		goto end
	}
	data, err = siteFile.ReadFile()
	if err != nil {
		err = NewErr(ErrWritingSiteFile, siteFile.ErrKV(), err)
		goto end
	}
	err = yaml.Unmarshal(data, &doc)
	if err != nil {
		err = NewErr(ErrWritingSiteFile, siteFile.ErrKV(), err)
		goto end
	}
	items, err = itemsNode(&doc)
	if err != nil {
		err = WithErr(err, siteFile.ErrKV())
		goto end
	}
	for _, post := range file.Posts {
		err = setItem(items, conflictItem(post))
		if err != nil {
			err = NewErr(ErrWritingSiteFile, siteFile.ErrKV(), "id", post.ID, err)
			goto end
		}
		n++
	}
	enc = yaml.NewEncoder(&out)
	enc.SetIndent(2)
	err = enc.Encode(&doc)
	if err != nil {
		err = NewErr(ErrWritingSiteFile, siteFile.ErrKV(), err)
		goto end
	}
	_, err = sitespec.Parse(out.Bytes(), siteFile)
	if err != nil {
		err = NewErr(ErrConflictsInvalid, fp.ErrKV(), err)
		goto end
	}
	err = siteFile.WriteFile(out.Bytes(), 0o644)
	if err != nil {
		err = NewErr(ErrWritingSiteFile, siteFile.ErrKV(), err)
		goto end
	}
	err = fp.Remove()
	if err != nil {
		err = NewErr(ErrWritingConflicts, fp.ErrKV(), err)
	}
end:
	return n, err
}

// conflictItem is the site file item for a reviewed post.
func conflictItem(post ConflictFilePost) (item sitespec.Item) {
	item = sitespec.Item{ID: post.ID}
	if post.Action == SkipChoice {
		item.Action = sitespec.SkipAction
		goto end
	}
	item.URL = post.URL
	if item.URL == "" {
		item.URL = post.WordPressURL
	}
	if post.Title != "" && post.Title != post.WordPressTitle {
		item.FrontMatter = map[string]any{"title": post.Title}
	}
end:
	return item
}

// itemsNode is the site file's items list, added when it has none.
func itemsNode(doc *yaml.Node) (items *yaml.Node, err error) {
	var root *yaml.Node

	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		err = NewErr(ErrNotSiteFile)
		goto end
	}
	root = doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "items" {
			items = root.Content[i+1]
			goto end
		}
	}
	items = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "items"}, items)
end:
	return items, err
}

// setItem replaces the item with the same ID, or adds it.
func setItem(items *yaml.Node, item sitespec.Item) (err error) {
	var node yaml.Node
	var have sitespec.Item

	err = node.Encode(item)
	if err != nil {
		goto end
	}
	for i, n := range items.Content {
		have = sitespec.Item{}
		err = n.Decode(&have)
		if err != nil {
			goto end
		}
		if have.ID == item.ID {
			items.Content[i] = &node
			goto end
		}
	}
	items.Content = append(items.Content, &node)
end:
	return err
}
