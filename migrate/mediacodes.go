package migrate

import (
	"cmp"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// mediaShortcodes are WordPress's own shortcodes for uploads. Valjean needs
// the site's attachments to convert them; one that names none is left as it
// is and reported.
var mediaShortcodes = map[string]func(c *converter, sc shortcode, a map[string]string) string{
	"gallery":  (*converter).gallery,
	"audio":    (*converter).audio,
	"video":    (*converter).video,
	"playlist": (*converter).playlist,
}

const (
	imageMedia = "image"
	audioMedia = "audio"
	videoMedia = "video"
)

// mediaTypes maps a kind of media to its file extensions and their types, as
// WordPress knows them.
var mediaTypes = map[string]map[string]string{
	imageMedia: {
		"jpg": "image/jpeg", "jpeg": "image/jpeg", "jpe": "image/jpeg", "gif": "image/gif", "png": "image/png",
		"bmp": "image/bmp", "tif": "image/tiff", "tiff": "image/tiff", "webp": "image/webp", "avif": "image/avif",
		"ico": "image/x-icon", "heic": "image/heic", "svg": "image/svg+xml",
	},
	audioMedia: {"mp3": "audio/mpeg", "ogg": "audio/ogg", "flac": "audio/flac", "m4a": "audio/mpeg", "wav": "audio/wav"},
	videoMedia: {"mp4": "video/mp4", "m4v": "video/mp4", "webm": "video/webm", "ogv": "video/ogg", "flv": "video/x-flv"},
}

// mediaSources are the attributes that name a file, in WordPress's order.
var mediaSources = map[string][]string{
	audioMedia: {"src", "mp3", "ogg", "flac", "m4a", "wav"},
	videoMedia: {"src", "mp4", "m4v", "webm", "ogv", "flv"},
}

// converts reports whether the converter has its own version of a shortcode
// that needs the site around the post.
func (c *converter) converts(name string) bool {
	return c.planner != nil && (mediaShortcodes[name] != nil || formShortcodes[name] != "")
}

// ownShortcode is what one of mediaShortcodes or formShortcodes becomes, or ""
// when the sources lack what it shows. keep isn't nil for a form: its caller
// calls it once out, which is "" for a form that is left out, is in the page.
func (c *converter) ownShortcode(sc shortcode) (out string, keep func()) {
	var a map[string]string

	if !c.converts(sc.name) {
		goto end
	}
	if formShortcodes[sc.name] != "" {
		out, keep = c.placeShortcodeForm(sc)
		goto end
	}
	a, _ = parseAttributes(sc.attrs)
	out = mediaShortcodes[sc.name](c, sc, a)
end:
	return out, keep
}

// mediaType is a file's type if it is of this kind of media, or "".
func mediaType(kind, file string) string {
	file, _ = splitSuffix(file)
	return mediaTypes[kind][strings.ToLower(strings.TrimPrefix(path.Ext(file), "."))]
}

// fileOf is an attachment's file, or "" when it isn't of this kind.
func (c *converter) fileOf(kind string, att *wpsrc.Post) (file string) {
	if att == nil || att.Type != wpsrc.AttachmentType || att.Status == "trash" {
		goto end
	}
	file = c.planner.attachmentFile(c.entry.site, att)
	if mediaType(kind, file) == "" {
		file = ""
	}
end:
	return file
}

// attachments are the uploads a shortcode shows, chosen and sorted as
// WordPress does: those in ids, or those attached to the post.
func (c *converter) attachments(kind string, sc shortcode, a map[string]string) (atts []*wpsrc.Post) {
	var site *wpsrc.Site
	var parent *wpsrc.Post
	var include, orderBy string
	var exclude []int
	var missing []string
	var id int

	site = c.entry.site.Source.Site
	include = cmp.Or(a["ids"], a["include"])
	orderBy = a["orderby"]
	if include != "" {
		if a["ids"] != "" && orderBy == "" {
			orderBy = "post__in"
		}
		for _, id = range idList(include) {
			if c.fileOf(kind, site.Posts[id]) == "" {
				missing = append(missing, strconv.Itoa(id))
				continue
			}
			atts = append(atts, site.Posts[id])
		}
		if len(missing) > 0 {
			c.warn("[%s]: the sources have no %s %s", sc.name, kind, strings.Join(missing, ", "))
		}
		goto end
	}
	id = c.entry.post.ID
	if a["id"] != "" {
		id = atoi(a["id"])
	}
	parent = site.Posts[id]
	if parent == nil || parent != c.entry.post && parent.Status != wpsrc.PublishStatus {
		goto end
	}
	exclude = idList(a["exclude"])
	for _, att := range site.SortedPosts() {
		if att.Parent == id && !slices.Contains(exclude, att.ID) && c.fileOf(kind, att) != "" {
			atts = append(atts, att)
		}
	}
end:
	sortAttachments(atts, orderBy, a["order"])
	return atts
}

// sortAttachments sorts by the first field WordPress was told to use. A
// random order can't be kept, so then they stay as they are.
func sortAttachments(atts []*wpsrc.Post, orderBy, order string) {
	var field string
	var compare func(a, b *wpsrc.Post) int

	field, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(orderBy)), " ")
	switch field {
	case "post__in", "rand", "none":
		return
	case "title", "post_title":
		compare = func(a, b *wpsrc.Post) int {
			return cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		}
	case "date", "post_date":
		compare = func(a, b *wpsrc.Post) int { return cmp.Compare(a.Date, b.Date) }
	case "id":
		compare = func(a, b *wpsrc.Post) int { return 0 }
	default:
		compare = func(a, b *wpsrc.Post) int { return cmp.Compare(a.MenuOrder, b.MenuOrder) }
	}
	slices.SortStableFunc(atts, func(a, b *wpsrc.Post) (n int) {
		n = cmp.Or(compare(a, b), cmp.Compare(a.ID, b.ID))
		if strings.EqualFold(order, "desc") {
			n = -n
		}
		return n
	})
}

func idList(s string) (ids []int) {
	for _, field := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		ids = append(ids, atoi(field))
	}
	return ids
}

// atoi is a number, or 0.
func atoi(s string) (n int) {
	var err error

	n, err = strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		n = 0
	}
	return n
}

// gallery converts [gallery] to the HTML WordPress's own gallery made.
func (c *converter) gallery(sc shortcode, a map[string]string) (out string) {
	var b strings.Builder
	var atts []*wpsrc.Post
	var size, file, caption string
	var columns int

	atts = c.attachments(imageMedia, sc, a)
	if len(atts) == 0 {
		goto end
	}
	columns = 3
	if a["columns"] != "" {
		columns = max(atoi(a["columns"]), 0)
	}
	size = cmp.Or(a["size"], "thumbnail")
	b.WriteString(`<div class="gallery gallery-columns-` + strconv.Itoa(columns) + ` gallery-size-` + esc(size) + `"`)
	if columns > 0 {
		// A theme's CSS can lay the gallery out with this one number.
		b.WriteString(` style="--columns: ` + strconv.Itoa(columns) + `"`)
	}
	b.WriteString(">\n")
	for _, att := range atts {
		file = c.fileOf(imageMedia, att)
		b.WriteString(`<figure class="gallery-item"><div class="gallery-icon">`)
		if a["link"] != "none" {
			b.WriteString(`<a href="` + esc(file) + `">`)
		}
		b.WriteString(imageTag(att, file, size))
		if a["link"] != "none" {
			b.WriteString("</a>")
		}
		b.WriteString("</div>")
		caption = c.captionOf(att)
		if caption != "" {
			b.WriteString(`<figcaption class="wp-caption-text gallery-caption">` + caption + "</figcaption>")
		}
		b.WriteString("</figure>\n")
	}
	b.WriteString("</div>")
	out = b.String()
end:
	return out
}

// captionOf is an attachment's caption, which may hold HTML, on one line.
func (c *converter) captionOf(att *wpsrc.Post) string {
	return c.rewriteLinks(strings.Join(strings.Fields(att.Excerpt), " "))
}

// imageTag is an <img> for an image at one of the sizes WordPress made, or
// the whole image when it didn't make that size.
func imageTag(att *wpsrc.Post, file, size string) string {
	var v any
	var meta, sized wpsrc.PHPArray
	var width, height string

	v, _ = wpsrc.ParsePHP(att.MetaValue("_wp_attachment_metadata"))
	meta, _ = v.(wpsrc.PHPArray)
	width, height = meta.Text("width"), meta.Text("height")
	sized = meta.Array("sizes").Array(size)
	if sized.Text("file") != "" {
		file = file[:strings.LastIndex(file, "/")+1] + sized.Text("file")
		width, height = sized.Text("width"), sized.Text("height")
	}
	return imgHTML("", `<img src="`+esc(file)+`" alt="`+esc(decodeEntities(att.MetaValue("_wp_attachment_image_alt")))+
		`" width="`+esc(width)+`" height="`+esc(height)+`">`, "")
}

// audio converts [audio] to the browser's own player.
func (c *converter) audio(sc shortcode, a map[string]string) (out string) {
	return c.player(audioMedia, sc, a)
}

// video converts [video], or embeds a YouTube or Vimeo video it names.
func (c *converter) video(sc shortcode, a map[string]string) (out string) {
	var ok bool

	out, ok = embedFor(a["src"])
	if !ok {
		out = c.player(videoMedia, sc, a)
	}
	return out
}

// player is an <audio> or <video> element for the files a shortcode names,
// or else for the first one attached to the post.
func (c *converter) player(kind string, sc shortcode, a map[string]string) (out string) {
	var b strings.Builder
	var sources []string
	var atts []*wpsrc.Post
	var inner string

	for _, name := range mediaSources[kind] {
		if a[name] == "" {
			continue
		}
		if mediaType(kind, a[name]) != "" {
			sources = append(sources, a[name])
			continue
		}
		if name == "src" {
			// WordPress links to a file it can't play.
			out = `<a href="` + esc(c.rewrite(a[name])) + `">` + esc(a[name]) + "</a>"
			goto end
		}
	}
	if len(sources) == 0 {
		atts = c.attachments(kind, shortcode{name: sc.name}, map[string]string{})
		if len(atts) == 0 {
			goto end
		}
		sources = []string{c.fileOf(kind, atts[0])}
	}
	b.WriteString("<" + kind + ` class="wp-` + kind + `-shortcode" controls`)
	for _, name := range []string{"loop", "autoplay", "muted"} {
		if isTrue(a[name]) {
			b.WriteString(" " + name)
		}
	}
	b.WriteString(` preload="` + preload(kind, a["preload"]) + `"`)
	if kind == videoMedia {
		for _, name := range []string{"width", "height"} {
			if atoi(a[name]) > 0 {
				b.WriteString(" " + name + `="` + strconv.Itoa(atoi(a[name])) + `"`)
			}
		}
		if a["poster"] != "" {
			b.WriteString(` poster="` + esc(c.rewrite(a["poster"])) + `"`)
		}
		// Subtitles are <track> elements inside the shortcode.
		inner = c.rewriteLinks(strings.Join(strings.Fields(sc.content), " "))
	}
	b.WriteString(">")
	for _, src := range sources {
		b.WriteString(`<source type="` + mediaType(kind, src) + `" src="` + esc(c.rewrite(src)) + `">`)
	}
	b.WriteString(inner + "</" + kind + ">")
	out = b.String()
end:
	return out
}

// isTrue reads a shortcode's yes or no as WordPress does.
func isTrue(s string) bool {
	return s != "" && s != "0" && !strings.EqualFold(s, "false")
}

func preload(kind, value string) (out string) {
	switch {
	case value == "none", value == "metadata", value == "auto":
		out = value
	case kind == videoMedia:
		out = "metadata"
	default:
		out = "none"
	}
	return out
}

// playlist converts [playlist] to a list of players, since WordPress's one
// player needs its JavaScript.
func (c *converter) playlist(sc shortcode, a map[string]string) (out string) {
	var b strings.Builder
	var atts []*wpsrc.Post
	var kind, tag, title string

	kind = audioMedia
	if a["type"] != "" && a["type"] != audioMedia {
		kind = videoMedia
	}
	atts = c.attachments(kind, sc, a)
	if len(atts) == 0 {
		goto end
	}
	tag = "ol"
	if a["tracknumbers"] != "" && !isTrue(a["tracknumbers"]) {
		tag = "ul"
	}
	b.WriteString("<" + tag + ` class="wp-playlist wp-` + kind + `-playlist">` + "\n")
	for _, att := range atts {
		title = c.captionOf(att)
		if title == "" {
			title = esc(pageTitle(att))
		}
		b.WriteString("<li>" + title + artist(att, a) + "<br>" +
			c.player(kind, shortcode{name: sc.name}, map[string]string{"src": c.fileOf(kind, att)}) + "</li>\n")
	}
	b.WriteString("</" + tag + ">")
	out = b.String()
end:
	return out
}

// artist is " by Name" when WordPress found a name in the file.
func artist(att *wpsrc.Post, a map[string]string) (out string) {
	var v any
	var meta wpsrc.PHPArray

	if a["artists"] != "" && !isTrue(a["artists"]) {
		goto end
	}
	v, _ = wpsrc.ParsePHP(att.MetaValue("_wp_attachment_metadata"))
	meta, _ = v.(wpsrc.PHPArray)
	if meta.Text("artist") != "" {
		out = " by " + esc(meta.Text("artist"))
	}
end:
	return out
}
