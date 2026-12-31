package migrate

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mikeschinkel/go-dt"
)

// Media states.
const (
	MediaLocal      = "local"      // found in a docroot
	MediaDownload   = "download"   // to be fetched from a live site
	MediaMissing    = "missing"    // found nowhere
	MediaExists     = "exists"     // already in the Hugo site's static dir
	MediaCopied     = "copied"     // copied from a docroot
	MediaDownloaded = "downloaded" // fetched from a live site
)

// MediaRef is one media file the content links to.
type MediaRef struct {
	// Path is the file's URL path, as linked.
	Path string
	// Sites are the sites whose content links it, in the order seen.
	Sites []*SitePlan
	// State is one of the Media* constants.
	State string
	// Source is the docroot file, or the URL it was or would be fetched from.
	Source string
	// Reason says why a file is missing.
	Reason string
	// Use, when set, is the file the content links to instead of Path: Path
	// was a resized copy that could not be found, and Use is its original.
	Use string
}

var (
	// reSizedCopy is a resized copy WordPress made, such as pic-300x169.jpg.
	reSizedCopy = regexp.MustCompile(`^(.+)-\d+x\d+(\.[A-Za-z0-9]+)$`)
	// reScaledCopy is the copy WordPress 5.3+ makes of a big upload.
	reScaledCopy = regexp.MustCompile(`^(.+)-scaled(\.[A-Za-z0-9]+)$`)
)

// originals lists the files a resized copy may have been made from, largest
// first: the upload itself, then WordPress's -scaled copy of it.
func originals(path string) (paths []string) {
	var m []string

	m = reSizedCopy.FindStringSubmatch(path)
	if m != nil {
		paths = []string{m[1] + m[2], m[1] + "-scaled" + m[2]}
		goto end
	}
	m = reScaledCopy.FindStringSubmatch(path)
	if m != nil {
		paths = []string{m[1] + m[2]}
	}
end:
	return paths
}

var mediaExts = `jpe?g|png|gif|webp|svg|bmp|ico|tiff?|avif|pdf|zip|gz|tgz|mp3|m4a|wav|ogg|oga|flac|mp4|m4v|mov|webm|ogv|flv|avi|docx?|xlsx?|pptx?|odt|ods|txt|csv|swf`

// mediaMatcher finds site-relative media links in converted content.
type mediaMatcher struct {
	re *regexp.Regexp
}

func newMediaMatcher(uploads []string) (m *mediaMatcher, err error) {
	var parts []string
	var re *regexp.Regexp

	for _, u := range uploads {
		parts = append(parts, regexp.QuoteMeta(strings.TrimSuffix(u, "/"))+`/[^\s"'()<>\]?#]+`)
	}
	parts = append(parts, `/[^\s"'()<>\]?#]+\.(?i:`+mediaExts+`)`)
	re, err = regexp.Compile(`(?:^|["'(=\s])((?:` + strings.Join(parts, "|") + `))`)
	if err != nil {
		err = NewErr(ErrInvalidUploadsPath, "uploads", strings.Join(uploads, ", "), err)
		goto end
	}
	m = &mediaMatcher{re: re}
end:
	return m, err
}

// scanMedia records every media file a converted body links to.
func (p *planner) scanMedia(body string, sp *SitePlan) {
	for _, m := range p.mediaRE.re.FindAllStringSubmatch(body, -1) {
		p.addMedia(m[1], sp)
	}
}

// addMedia records one media path linked from a site's content.
func (p *planner) addMedia(path string, sp *SitePlan) {
	var ref *MediaRef

	path, _ = splitSuffix(path)
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "..") || strings.HasSuffix(path, "/") {
		return
	}
	ref = p.media[path]
	if ref == nil {
		ref = &MediaRef{Path: path}
		p.media[path] = ref
	}
	for _, s := range ref.Sites {
		if s == sp {
			return
		}
	}
	ref.Sites = append(ref.Sites, sp)
}

// diskPath is a URL path as a file path: percent-escapes decoded.
func diskPath(urlPath string) string {
	return strings.TrimPrefix(unescapePath(urlPath), "/")
}

// ResolveMedia decides where each media file comes from, without copying or
// downloading anything.
func (plan *Plan) ResolveMedia() (err error) {
	for _, ref := range plan.Media {
		err = plan.resolveRef(ref)
		if err != nil {
			goto end
		}
	}
	plan.applyOriginals()
end:
	return err
}

func (plan *Plan) resolveRef(ref *MediaRef) (err error) {
	var dest, src dt.Filepath
	var docroot dt.Filepath
	var exists bool

	dest = dt.FilepathJoin3(plan.SiteDir, plan.Settings.StaticDir, diskPath(ref.Path))
	exists, err = dest.Exists()
	if err != nil {
		goto end
	}
	if exists {
		ref.State, ref.Source = MediaExists, string(dest)
		goto end
	}
	for _, path := range append([]string{ref.Path}, originals(ref.Path)...) {
		for _, sp := range plan.mediaSites(ref) {
			if sp.Spec.Sources.Docroot == "" {
				continue
			}
			docroot, err = sp.Spec.Path(sp.Spec.Sources.Docroot)
			if err != nil {
				goto end
			}
			src = dt.FilepathJoin(docroot, diskPath(path))
			exists, err = src.Exists()
			if err != nil {
				goto end
			}
			if exists {
				ref.State, ref.Source = MediaLocal, string(src)
				ref.useOriginal(path)
				goto end
			}
		}
		if path == ref.Path {
			continue
		}
		// An original already in the Hugo site needs no copying.
		exists, err = dt.FilepathJoin3(plan.SiteDir, plan.Settings.StaticDir, diskPath(path)).Exists()
		if err != nil {
			goto end
		}
		if exists {
			ref.State, ref.Source = MediaExists, path
			ref.useOriginal(path)
			goto end
		}
	}
	if !plan.Settings.Download {
		ref.State, ref.Reason = MediaMissing, "not in any docroot; downloads are off"
		goto end
	}
	ref.State, ref.Source = MediaDownload, "https://"+ref.Sites[0].Spec.Domains[0]+ref.Path
end:
	return err
}

// useOriginal records that the content should link to path instead.
func (ref *MediaRef) useOriginal(path string) {
	if path != ref.Path {
		ref.Use = path
	}
}

// destPath is the URL path of the file Write puts in the static directory.
func (ref *MediaRef) destPath() (path string) {
	path = ref.Path
	if ref.Use != "" {
		path = ref.Use
	}
	return path
}

// mediaSites returns the sites to look in: the linking sites first, then the rest.
func (plan *Plan) mediaSites(ref *MediaRef) (sites []*SitePlan) {
	var seen map[*SitePlan]bool

	seen = map[*SitePlan]bool{}
	for _, sp := range append(append([]*SitePlan{}, ref.Sites...), plan.Sites...) {
		if seen[sp] {
			continue
		}
		seen[sp] = true
		sites = append(sites, sp)
	}
	return sites
}

// MediaProgress reports one media file handled during Write.
type MediaProgress func(ref *MediaRef, done, total int)

// fetchMedia copies or downloads every resolved media file.
func (plan *Plan) fetchMedia(ctx context.Context, progress MediaProgress) (err error) {
	var client *http.Client
	var dest dt.Filepath
	var downloaded int

	client = plan.httpClient
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	for i, ref := range plan.Media {
		dest = dt.FilepathJoin3(plan.SiteDir, plan.Settings.StaticDir, diskPath(ref.destPath()))
		switch ref.State {
		case MediaLocal:
			err = copyFile(dt.Filepath(ref.Source), dest)
			if err != nil {
				goto end
			}
			ref.State = MediaCopied
		case MediaDownload:
			if downloaded > 0 && plan.Settings.Throttle > 0 {
				err = sleep(ctx, plan.Settings.Throttle)
				if err != nil {
					goto end
				}
			}
			downloaded++
			err = plan.download(ctx, client, ref)
			if err != nil {
				goto end
			}
		}
		if progress != nil {
			progress(ref, i+1, len(plan.Media))
		}
	}
end:
	return err
}

// download fetches one file from each linking site's domains in turn, and
// when a resized copy is gone, its original. A failure marks the file
// missing; it does not stop the conversion. Only a cancelled context is an
// error.
func (plan *Plan) download(ctx context.Context, client *http.Client, ref *MediaRef) (err error) {
	var reasons []string
	var reason, u string
	var dest dt.Filepath
	var ok bool

	for i, path := range append([]string{ref.Path}, originals(ref.Path)...) {
		if i > 0 && plan.Settings.Throttle > 0 {
			err = sleep(ctx, plan.Settings.Throttle)
			if err != nil {
				goto end
			}
		}
		dest = dt.FilepathJoin3(plan.SiteDir, plan.Settings.StaticDir, diskPath(path))
		for _, sp := range plan.mediaSites(ref) {
			for _, domain := range sp.Spec.Domains {
				u = "https://" + domain + path
				ok, reason = plan.fetch(ctx, client, u, dest)
				if ok {
					ref.State, ref.Source = MediaDownloaded, u
					ref.useOriginal(path)
					goto end
				}
				reasons = append(reasons, u+": "+reason)
				if ctx.Err() != nil {
					goto missing
				}
			}
		}
	}
missing:
	ref.State, ref.Reason = MediaMissing, strings.Join(reasons, "; ")
end:
	return err
}

// applyOriginals points every link to a resized copy that was replaced by
// its original at the original: page bodies, featured images, sidebars and
// redirects.
func (plan *Plan) applyOriginals() {
	var r *strings.Replacer
	var pairs []string
	var img []string
	var ok bool

	for _, ref := range plan.Media {
		if ref.Use != "" {
			pairs = append(pairs, ref.Path, ref.Use)
		}
	}
	if len(pairs) == 0 {
		return
	}
	r = strings.NewReplacer(pairs...)
	for _, page := range plan.Pages {
		page.Body = r.Replace(page.Body)
		page.Featured = r.Replace(page.Featured)
		img, ok = page.frontMatter.Get("images").([]string)
		if ok {
			for i := range img {
				img[i] = r.Replace(img[i])
			}
		}
	}
	for _, sidebar := range plan.Sidebars {
		for _, w := range sidebar.Widgets {
			w.Body = r.Replace(w.Body)
		}
	}
	for k, to := range plan.Redirects.Exact {
		plan.Redirects.Exact[k] = r.Replace(to)
	}
	for _, ids := range plan.Redirects.IDs {
		for id, to := range ids {
			ids[id] = r.Replace(to)
		}
	}
	for i := range plan.Shortlinks {
		plan.Shortlinks[i].To = r.Replace(plan.Shortlinks[i].To)
	}
}

// fetch downloads u into dest, reporting why it failed.
func (plan *Plan) fetch(ctx context.Context, client *http.Client, u string, dest dt.Filepath) (ok bool, reason string) {
	var req *http.Request
	var resp *http.Response
	var err error

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		reason = err.Error()
		goto end
	}
	req.Header.Set("User-Agent", plan.Settings.UserAgent)
	resp, err = client.Do(req)
	if err != nil {
		reason = err.Error()
		goto end
	}
	defer closeBody(resp)
	if resp.StatusCode != http.StatusOK {
		reason = "HTTP " + strconv.Itoa(resp.StatusCode)
		goto end
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") && !strings.HasSuffix(strings.ToLower(u), ".html") {
		reason = "got an HTML page instead of the file"
		goto end
	}
	err = writeReader(resp.Body, dest)
	if err != nil {
		reason = err.Error()
		goto end
	}
	ok = true
end:
	return ok, reason
}

// closeBody drains and closes a response body so the connection is reused.
// The file is already written or rejected, so errors here change nothing.
func closeBody(resp *http.Response) {
	var err error

	_, err = io.Copy(io.Discard, resp.Body)
	err = errors.Join(err, resp.Body.Close())
	if err != nil {
		return
	}
}

func sleep(ctx context.Context, d time.Duration) (err error) {
	var t *time.Timer

	t = time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		err = ctx.Err()
	case <-t.C:
	}
	return err
}

// copyFile copies src to dest, creating dest's directory.
func copyFile(src, dest dt.Filepath) (err error) {
	var in *os.File

	in, err = src.Open()
	if err != nil {
		err = NewErr(ErrCopyingMedia, src.ErrKV(), err)
		goto end
	}
	defer closeFile(in)
	err = writeReader(in, dest)
end:
	return err
}

// writeReader writes r to dest through a temporary file, so an interrupted
// copy never leaves a partial file behind.
func writeReader(r io.Reader, dest dt.Filepath) (err error) {
	var out *os.File
	var tmp dt.Filepath

	err = dest.Dir().MkdirAll(0o755)
	if err != nil {
		err = NewErr(ErrWritingFile, dest.ErrKV(), err)
		goto end
	}
	tmp = dt.Filepath(string(dest) + ".valjean-tmp")
	out, err = tmp.Create()
	if err != nil {
		err = NewErr(ErrWritingFile, dest.ErrKV(), err)
		goto end
	}
	_, err = io.Copy(out, r)
	if err != nil {
		closeFile(out)
		err = NewErr(ErrWritingFile, dest.ErrKV(), CombineErrs([]error{err, tmp.Remove()}))
		goto end
	}
	err = out.Close()
	if err != nil {
		err = NewErr(ErrWritingFile, dest.ErrKV(), err)
		goto end
	}
	err = tmp.Rename(dest)
	if err != nil {
		err = NewErr(ErrWritingFile, dest.ErrKV(), err)
	}
end:
	return err
}

func closeFile(f *os.File) {
	err := f.Close()
	if err != nil {
		return
	}
}
