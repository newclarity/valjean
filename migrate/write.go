package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/mikeschinkel/go-dt"
)

// WriteArgs is what Write needs.
type WriteArgs struct {
	Context context.Context
	// Force writes even when the output directories already hold content.
	Force bool
	// MediaProgress, when set, is told about each media file.
	MediaProgress MediaProgress
}

// WriteResult says what Write did.
type WriteResult struct {
	Pages    int
	Terms    int
	Archives int
	Files    []string // other files written, relative to the site root
	// PermalinksAdded is true when the Hugo config got valjean's block.
	PermalinksAdded bool
	// MenusAdded is true when the Hugo config got the WordPress menus.
	MenusAdded bool
	// FormsAdded is true when the Hugo config got the forms' keys.
	FormsAdded bool
}

// ExistingContent counts the Markdown pages already in the directories the
// plan writes pages to, ignoring _index.md list pages the plan has no page for.
func (plan *Plan) ExistingContent() (count int, dirs []string, err error) {
	var dir dt.DirPath
	var exists bool
	var n int

	for _, rel := range plan.outputDirs() {
		dir = dt.DirPathJoin(plan.SiteDir, rel)
		exists, err = dir.Exists()
		if err != nil {
			goto end
		}
		if !exists {
			continue
		}
		n = 0
		for de, walkErr := range dir.WalkFiles() {
			if walkErr != nil {
				err = walkErr
				goto end
			}
			if strings.HasSuffix(string(de.Rel), ".md") && string(de.Rel.Base()) != "_index.md" {
				n++
			}
		}
		if n > 0 {
			count += n
			dirs = append(dirs, rel)
		}
	}
	for _, page := range plan.Pages {
		if !page.List {
			continue
		}
		exists, err = plan.file(page.indexPath()).Exists()
		if err != nil {
			goto end
		}
		if exists {
			count++
			dirs = append(dirs, page.indexPath())
		}
	}
end:
	return count, dirs, err
}

// outputDirs lists the directories pages go to, relative to the site root.
func (plan *Plan) outputDirs() (dirs []string) {
	var seen map[string]bool
	var dir string

	seen = map[string]bool{}
	for _, page := range plan.Pages {
		if page.List {
			continue
		}
		dir = topDirOf(page.Bundle, plan.Settings)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	return dirs
}

// topDirOf returns the configured directory a bundle is under.
func topDirOf(bundle string, s Settings) (dir string) {
	for _, d := range []string{s.PostsDir, s.PagesDir} {
		if strings.HasPrefix(bundle, strings.TrimSuffix(d, "/")+"/") {
			dir = d
			goto end
		}
	}
	dir = bundle[:strings.LastIndex(bundle, "/")]
end:
	return dir
}

// Write writes the plan into the Hugo site.
func (plan *Plan) Write(args WriteArgs) (result *WriteResult, err error) {
	var count int
	var dirs []string

	result = &WriteResult{}
	if plan.HasFatal() {
		err = NewErr(ErrPlanHasProblems)
		goto end
	}
	if !args.Force {
		count, dirs, err = plan.ExistingContent()
		if err != nil {
			goto end
		}
		if count > 0 {
			err = NewErr(ErrExistingContent, "pages", count, "dirs", strings.Join(dirs, ", "))
			goto end
		}
	}
	// Media first: a download that falls back to an original changes the
	// links the pages are written with.
	err = plan.fetchMedia(args.Context, args.MediaProgress)
	if err != nil {
		goto end
	}
	plan.applyOriginals()
	for _, page := range plan.Pages {
		err = plan.bundleFeatured(page)
		if err != nil {
			goto end
		}
		plan.mapFrontMatter(page)
		err = plan.writePage(page)
		if err != nil {
			goto end
		}
		result.Pages++
	}
	err = plan.writePermalinks(result)
	if err != nil {
		goto end
	}
	err = plan.writeMenus(result)
	if err != nil {
		goto end
	}
	err = plan.writeForms(result)
	if err != nil {
		goto end
	}
	result.Terms, err = plan.writeTermPages()
	if err != nil {
		goto end
	}
	result.Archives, err = plan.writeArchives()
	if err != nil {
		goto end
	}
	err = plan.writeDataFiles(result)
	if err != nil {
		goto end
	}
	err = plan.writeCommentsPartial(result)
	if err != nil {
		goto end
	}
	err = plan.writeListShortcodes(result)
	if err != nil {
		goto end
	}
	err = plan.writeSidebars(result)
	if err != nil {
		goto end
	}
	err = plan.writeReports(result)
end:
	return result, err
}

func (plan *Plan) file(rel string) dt.Filepath {
	return dt.FilepathJoin(plan.SiteDir, rel)
}

func (plan *Plan) writeFile(rel string, data []byte) (err error) {
	var fp dt.Filepath

	fp = plan.file(rel)
	err = fp.Dir().MkdirAll(0o755)
	if err != nil {
		err = NewErr(ErrWritingFile, fp.ErrKV(), err)
		goto end
	}
	err = fp.WriteFile(data, 0o644)
	if err != nil {
		err = NewErr(ErrWritingFile, fp.ErrKV(), err)
	}
end:
	return err
}

// Markdown returns a page's index.md text.
func (page *Page) Markdown() (out string, err error) {
	var y []byte

	y, err = yaml.Marshal(page.frontMatter)
	if err != nil {
		err = NewErr(ErrWritingFile, "page", page.Bundle, err)
		goto end
	}
	out = "---\n" + string(y) + "---\n\n" + page.Body + "\n"
end:
	return out, err
}

func (plan *Plan) writePage(page *Page) (err error) {
	var text string
	var data []byte

	text, err = page.Markdown()
	if err != nil {
		goto end
	}
	err = plan.writeFile(page.indexPath(), []byte(text))
	if err != nil {
		goto end
	}
	if len(page.Comments) == 0 {
		goto end
	}
	data, err = jsonBytes(page.Comments)
	if err != nil {
		goto end
	}
	err = plan.writeFile(page.Bundle+"/comments.json", data)
end:
	return err
}

// writeTermPages gives each term a list page titled with its display name.
func (plan *Plan) writeTermPages() (n int, err error) {
	var y []byte

	if !plan.Settings.TermPages {
		goto end
	}
	for tax, names := range plan.Terms {
		for slug, name := range names {
			y, err = yaml.Marshal(map[string]string{"title": name})
			if err != nil {
				goto end
			}
			err = plan.writeFile(plan.Settings.ContentDir+"/"+tax+"/"+slug+"/_index.md", []byte("---\n"+string(y)+"---\n"))
			if err != nil {
				goto end
			}
			n++
		}
	}
end:
	return n, err
}

// writeArchives writes /YYYY/ and /YYYY/MM/ archive stubs for "year" and
// "month" layouts to fill in.
func (plan *Plan) writeArchives() (n int, err error) {
	var years map[string]bool
	var y, m, dir string

	if !plan.Settings.DateArchives {
		goto end
	}
	dir = plan.Settings.ContentDir + "/dates"
	years = map[string]bool{}
	for ym := range plan.Months {
		y, m = ym[:4], ym[5:7]
		years[y] = true
		err = plan.writeFile(dir+"/"+y+"/"+m+".md", []byte(fmt.Sprintf(
			"---\ntitle: \"%s\"\nurl: /%s/%s/\nlayout: month\nyear: %s\nmonth: \"%s\"\n---\n", ym, y, m, y, m)))
		if err != nil {
			goto end
		}
		n++
	}
	for y = range years {
		err = plan.writeFile(dir+"/"+y+"/_index.md", []byte(fmt.Sprintf(
			"---\ntitle: \"%s\"\nurl: /%s/\nlayout: year\nyear: %s\n---\n", y, y, y)))
		if err != nil {
			goto end
		}
		n++
	}
	err = plan.writeFile(dir+"/_index.md", []byte("---\ntitle: dates\nbuild:\n  render: never\n---\n"))
end:
	return n, err
}

// writeDataFiles writes redirects in every turned-on format, and terms.json.
func (plan *Plan) writeDataFiles(result *WriteResult) (err error) {
	var data []byte
	var s Settings

	s = plan.Settings
	data, err = jsonBytes(plan.Redirects)
	if err != nil {
		goto end
	}
	err = plan.writeOutput(result, s.RedirectsJSON, data)
	if err != nil {
		goto end
	}
	if s.HasFormat(NetlifyFormat) {
		err = plan.writeOutput(result, s.NetlifyRedirects, netlifyRedirects(plan.Redirects, plan.Shortlinks))
		if err != nil {
			goto end
		}
	}
	if s.HasFormat(CloudflareFormat) {
		err = plan.writeOutput(result, s.CloudflareRedirects, netlifyRedirects(plan.Redirects, nil))
		if err != nil {
			goto end
		}
	}
	if s.HasFormat(ApacheFormat) {
		err = plan.writeOutput(result, s.ApacheRedirects, apacheRedirects(plan.Redirects, plan.Shortlinks))
		if err != nil {
			goto end
		}
	}
	if s.HasFormat(NginxFormat) {
		err = plan.writeOutput(result, s.NginxRedirects, nginxRedirects(plan.Redirects, plan.Shortlinks))
		if err != nil {
			goto end
		}
		if len(plan.Shortlinks) > 0 {
			err = plan.writeOutput(result, s.NginxMaps, nginxMaps(plan.Shortlinks))
			if err != nil {
				goto end
			}
		}
	}
	if !s.TermsJSON {
		goto end
	}
	data, err = jsonBytes(plan.Terms)
	if err != nil {
		goto end
	}
	err = plan.writeOutput(result, s.DataDir+"/terms.json", data)
end:
	return err
}

func (plan *Plan) writeOutput(result *WriteResult, rel string, data []byte) (err error) {
	err = plan.writeFile(rel, data)
	if err != nil {
		goto end
	}
	result.Files = append(result.Files, rel)
end:
	return err
}

// writeReports writes the missing-media and renamed-slugs reports.
func (plan *Plan) writeReports(result *WriteResult) (err error) {
	var b strings.Builder

	b.WriteString("# Media the content links to that valjean could not find or download.\n")
	b.WriteString("# path\treason\n")
	for _, ref := range plan.Media {
		if ref.State == MediaMissing {
			fmt.Fprintf(&b, "%s\t%s\n", ref.Path, ref.Reason)
		}
	}
	err = plan.writeOutput(result, plan.Settings.ReportsDir+"/missing-media.tsv", []byte(b.String()))
	if err != nil {
		goto end
	}
	err = plan.writeOutput(result, plan.Settings.ReportsDir+"/url-coverage.tsv", plan.coverageReport())
	if err != nil {
		goto end
	}
	err = plan.writeOutput(result, plan.Settings.OldURLs, plan.oldURLsReport())
	if err != nil {
		goto end
	}
	err = plan.writeOutput(result, plan.Settings.ReportsDir+"/unknown-shortcodes.tsv", plan.shortcodeReport())
	if err != nil {
		goto end
	}
	err = plan.writeOutput(result, plan.Settings.ReportsDir+"/meta-keys.tsv", plan.metaReport())
	if err != nil || len(plan.Renames) == 0 {
		goto end
	}
	b.Reset()
	b.WriteString("# Paths slug repair changed; each old path is kept as an alias.\n")
	b.WriteString("site\told\tnew\n")
	for _, r := range plan.Renames {
		fmt.Fprintf(&b, "%s\t%s\t%s\n", r.Site, r.Old, r.New)
	}
	err = plan.writeOutput(result, plan.Settings.ReportsDir+"/renamed-slugs.tsv", []byte(b.String()))
end:
	return err
}

// jsonBytes encodes v with one-space indentation and no HTML escaping.
func jsonBytes(v any) (data []byte, err error) {
	var buf bytes.Buffer
	var enc *json.Encoder

	enc = json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	err = enc.Encode(v)
	if err != nil {
		err = NewErr(ErrEncodingJSON, err)
		goto end
	}
	data = buf.Bytes()
end:
	return data, err
}

// bundleFeatured copies a post's featured image into its bundle as
// cover.<ext> and points images: at it, when config asks for that. The
// static copy stays: the body and attachment redirects may link it. A
// featured image that could not be found is left as it is.
func (plan *Plan) bundleFeatured(page *Page) (err error) {
	var src dt.Filepath
	var name string
	var exists bool

	if plan.Settings.FeaturedImage != FeaturedBundle || page.Featured == "" {
		goto end
	}
	src = dt.FilepathJoin3(plan.SiteDir, plan.Settings.StaticDir, diskPath(page.Featured))
	exists, err = src.Exists()
	if err != nil || !exists {
		goto end
	}
	name = "cover" + strings.ToLower(filepath.Ext(page.Featured))
	err = copyFile(src, plan.file(page.Bundle+"/"+name))
	if err != nil {
		goto end
	}
	page.frontMatter.Set("images", []string{name})
end:
	return err
}

// IndexFile is the name of a page's content file: index.md, or _index.md
// for a page with pages inside its bundle.
func (page *Page) IndexFile() (name string) {
	name = "index.md"
	if page.Branch {
		name = "_index.md"
	}
	return name
}

// indexPath is the page's content file, relative to the site root.
func (page *Page) indexPath() string {
	return page.Bundle + "/" + page.IndexFile()
}
