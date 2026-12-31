package migrate

import (
	"embed"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/newclarity/valjean/wpsrc"
)

// patternType is the post type of WordPress's synced patterns.
const patternType = "wp_block"

// listShortcodes are the Hugo shortcodes that stand in for blocks WordPress
// filled in as it showed a page, so those lists stay up to date in Hugo, and
// the one around a form's fields.
//
//go:embed hugo/shortcodes/*.html
var listShortcodes embed.FS

// listShortcodesPath is where they go, relative to the site root.
// layouts/shortcodes works in every Hugo version.
const listShortcodesPath = "layouts/shortcodes/valjean/"

// expandPatterns puts the content of each synced pattern in its place.
func (c *converter) expandPatterns(src string, depth int) string {
	if c.planner == nil || depth > maxPartDepth || !strings.Contains(src, "wp:block") {
		return src
	}
	return replaceBlocks(src, func(b *block) (text string, ok bool) {
		var pattern *wpsrc.Post

		if b.name != "block" {
			goto end
		}
		pattern = c.entry.site.Source.Site.Posts[b.number("ref")]
		if pattern == nil || pattern.Type != patternType || pattern.Status != wpsrc.PublishStatus {
			goto end
		}
		if b.attrs["content"] != nil {
			c.warn("the synced pattern %q had its text changed on this page, but the page has the pattern's own text now", pageTitle(pattern))
		}
		text, ok = c.expandPatterns(pattern.Content, depth+1), true
	end:
		return text, ok
	})
}

// convertBlocks converts the blocks WordPress filled in itself that Hugo, or
// the sources, can fill too. The others are left to be reported.
func (c *converter) convertBlocks(src string) string {
	if c.planner == nil {
		return src
	}
	return replaceBlocks(src, func(b *block) (text string, ok bool) {
		if reFormBlock.MatchString(b.name) && (b.name == jetpackFormBlock || !keepsForm(b.inner(src))) {
			text, ok = c.convertForm(src, b), true
			if text != "" {
				text = c.hold(text)
			}
			goto end
		}
		switch b.name {
		case "social-link":
			text, ok = socialLink(b), true
			goto end
		case "latest-posts":
			text = c.latestPosts(b)
		case "archives":
			text = c.archives(b)
		case "categories":
			text = c.categories(b)
		case "tag-cloud":
			text = c.tagCloud(b)
		case "page-list":
			text = c.pageList(b)
		case "latest-comments":
			text = c.latestComments(b)
		}
		ok = text != ""
		if ok {
			text = c.hold(text)
		}
	end:
		return text, ok
	})
}

// hugoList is a call of one of listShortcodes, which Write then adds to the
// site. args are names and values in turn; an empty value is left out.
func (c *converter) hugoList(name string, args ...string) string {
	var b strings.Builder

	c.planner.plan.ListShortcodes[name] = true
	b.WriteString("{{< valjean/" + name)
	for i := 0; i < len(args); i += 2 {
		if args[i+1] != "" {
			b.WriteString(" " + args[i] + "=" + strconv.Quote(args[i+1]))
		}
	}
	b.WriteString(" >}}")
	return b.String()
}

// section is the Hugo section of the configured posts or pages folder.
func (c *converter) section(dir string) (name string) {
	var content string

	content = strings.Trim(c.planner.plan.Settings.ContentDir, "/") + "/"
	name, _, _ = strings.Cut(strings.TrimPrefix(strings.Trim(dir, "/"), content), "/")
	return name
}

// flag is "true" when a block's setting is on, and otherwise "".
func (b *block) flag(key string) (s string) {
	var on bool

	on, _ = b.attrs[key].(bool)
	if on {
		s = "true"
	}
	return s
}

// count is a whole-number setting as text, or its default.
func (b *block) count(key string, standard int) string {
	if b.attrs[key] != nil {
		standard = b.number(key)
	}
	return strconv.Itoa(standard)
}

func (c *converter) latestPosts(b *block) (out string) {
	var tax, terms, by, order string
	var ok bool

	tax, terms, ok = c.categoryFilter(b)
	if !ok {
		goto end
	}
	if b.text("orderBy") == "title" {
		by = "title"
	}
	if b.text("order") == "asc" {
		order = "asc"
	}
	out = c.hugoList("latest-posts",
		"section", c.section(c.planner.plan.Settings.PostsDir),
		"count", b.count("postsToShow", 5),
		"by", by, "order", order, "taxonomy", tax, "terms", terms,
		"dates", b.flag("displayPostDate"),
		"authors", b.flag("displayAuthor"),
		"summaries", b.flag("displayPostContent"))
end:
	return out
}

// categoryFilter is the taxonomy and terms a Latest Posts block was limited
// to. ok is false when none of its categories became a Hugo term.
func (c *converter) categoryFilter(b *block) (tax, terms string, ok bool) {
	var ids []any
	var one map[string]any
	var id float64
	var slug string
	var slugs []string

	// WordPress once stored one ID, as a string.
	id = float64(atoi(b.text("categories")))
	if id > 0 {
		ids = append(ids, map[string]any{"id": id})
	}
	if ids == nil {
		ids, _ = b.attrs["categories"].([]any)
	}
	for _, v := range ids {
		one, _ = v.(map[string]any)
		id, _ = one["id"].(float64)
		slug = c.entry.site.Source.Site.TermSlugs[wpsrc.CategoryTaxonomy][int(id)]
		if slug == "" {
			continue
		}
		for _, t := range c.mapper.targets(wpsrc.CategoryTaxonomy, slug) {
			if tax == "" {
				tax = t.tax
			}
			if t.tax == tax && !slices.Contains(slugs, t.slug) {
				slugs = append(slugs, t.slug)
			}
		}
	}
	return tax, strings.Join(slugs, ","), len(ids) == 0 || len(slugs) > 0
}

func (c *converter) archives(b *block) string {
	var kind string

	if b.text("type") == "yearly" {
		kind = "yearly"
	}
	return c.hugoList("archives",
		"section", c.section(c.planner.plan.Settings.PostsDir),
		"type", kind,
		"counts", b.flag("showPostCounts"))
}

// taxonomyOf is the Hugo taxonomy a block lists, or "" when the site file
// leaves it out.
func (c *converter) taxonomyOf(b *block, standard string) (tax string) {
	tax = b.text("taxonomy")
	if tax == "" {
		tax = standard
	}
	return c.mapper.hugoTaxonomy(tax)
}

func (c *converter) categories(b *block) (out string) {
	var tax string

	tax = c.taxonomyOf(b, wpsrc.CategoryTaxonomy)
	if tax != "" {
		out = c.hugoList("categories", "taxonomy", tax, "counts", b.flag("showPostCounts"))
	}
	return out
}

func (c *converter) tagCloud(b *block) (out string) {
	var tax, smallest, largest, unit string

	tax = c.taxonomyOf(b, wpsrc.TagTaxonomy)
	if tax == "" {
		goto end
	}
	smallest, unit = fontSize(b.text("smallestFontSize"), "8")
	largest, _ = fontSize(b.text("largestFontSize"), "22")
	out = c.hugoList("tag-cloud", "taxonomy", tax,
		"count", b.count("numberOfTags", 45),
		"counts", b.flag("showTagCounts"),
		"smallest", smallest, "largest", largest, "unit", unit)
end:
	return out
}

// fontSize splits a size such as "1.5em"; the unit is pt unless it is one of
// CSS's.
func fontSize(s, standard string) (size, unit string) {
	var err error

	size = strings.TrimRight(s, "abcdefghijklmnopqrstuvwxyz%")
	unit = s[len(size):]
	_, err = strconv.ParseFloat(size, 64)
	if err != nil {
		size = standard
	}
	if !slices.Contains([]string{"px", "em", "rem", "%", "vw", "vh"}, unit) {
		unit = "pt"
	}
	return size, unit
}

func (c *converter) pageList(b *block) string {
	var root string
	var exclude []int
	var paths []string

	exclude = idList(b.text("exclude"))
	for _, e := range c.planner.entries {
		if e.site != c.entry.site {
			continue
		}
		if b.number("parentPageID") == e.post.ID {
			root = e.path
		}
		if slices.Contains(exclude, e.post.ID) {
			paths = append(paths, e.path)
		}
	}
	return c.hugoList("page-list", "section", c.section(c.planner.plan.Settings.PagesDir), "root", root, "exclude", strings.Join(paths, ","))
}

// commentExcerptWords is how much of a comment WordPress's list shows.
const commentExcerptWords = 20

// latestComments is the list as it was when the site was converted, since
// Hugo gets no new comments.
func (c *converter) latestComments(b *block) (out string) {
	type found struct {
		comment *wpsrc.Comment
		entry   *planned
	}
	var all []found
	var s strings.Builder
	var date time.Time
	var link, author string
	var words []string
	var excerpt, ok bool
	var err error

	for _, e := range c.planner.entries {
		if e.site != c.entry.site || e.draft {
			continue
		}
		for _, comment := range e.post.Comments {
			if comment.Approved == "1" {
				all = append(all, found{comment, e})
			}
		}
	}
	if len(all) == 0 {
		goto end
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i].comment, all[j].comment
		return a.DateGMT > b.DateGMT || a.DateGMT == b.DateGMT && a.ID > b.ID
	})
	excerpt, ok = b.attrs["displayExcerpt"].(bool)
	if !ok {
		excerpt = b.text("displayContent") != "none"
	}
	s.WriteString(`<ol class="wp-block-latest-comments">` + "\n")
	for _, f := range all[:min(len(all), atoi(b.count("commentsToShow", 5)))] {
		link = f.entry.path
		if c.planner.plan.Settings.Comments {
			link += "#comment-" + strconv.Itoa(f.comment.ID)
		}
		author = strings.TrimSpace(decodeEntities(f.comment.Author))
		if author == "" {
			author = "Anonymous"
		}
		s.WriteString("<li>" + esc(author) + ` on <a href="` + esc(link) + `">` + esc(pageTitle(f.entry.post)) + "</a>")
		date, err = time.Parse(time.DateTime, f.comment.DateGMT)
		if err == nil && (b.attrs["displayDate"] == nil || b.flag("displayDate") != "") {
			s.WriteString(` <time datetime="` + date.Format(time.DateOnly) + `">` + date.Format("January 2, 2006") + "</time>")
		}
		words = strings.Fields(decodeEntities(stripTags(f.comment.Content)))
		if len(words) > commentExcerptWords {
			words = append(words[:commentExcerptWords:commentExcerptWords], "…")
		}
		if excerpt && len(words) > 0 {
			s.WriteString("<p>" + esc(strings.Join(words, " ")) + "</p>")
		}
		s.WriteString("</li>\n")
	}
	s.WriteString("</ol>")
	out = s.String()
end:
	return out
}

// socialNames are the names WordPress gives services whose name isn't just
// their key with a capital letter.
var socialNames = map[string]string{
	"": "Icon", "fivehundredpx": "500px", "chain": "Link", "codepen": "CodePen", "deviantart": "DeviantArt",
	"feed": "RSS Feed", "github": "GitHub", "lastfm": "Last.fm", "linkedin": "LinkedIn", "share": "Share Icon",
	"soundcloud": "SoundCloud", "tiktok": "TikTok", "vk": "VK", "wordpress": "WordPress", "whatsapp": "WhatsApp",
	"youtube": "YouTube",
}

// socialLink is one link of a Social Icons block, by name since the icons
// belong to WordPress. WordPress shows none without an address.
func socialLink(b *block) (out string) {
	var link, label string
	var u *url.URL
	var err error
	var ok bool

	link = strings.TrimSpace(b.text("url"))
	if link == "" {
		goto end
	}
	u, err = url.Parse(link)
	switch {
	case strings.Contains(link, "@") && !strings.ContainsAny(link, "/: "):
		link = "mailto:" + link
	case (err != nil || u.Scheme == "") && !strings.HasPrefix(link, "//") && !strings.HasPrefix(link, "#"):
		link = "https://" + link
	}
	label = strings.TrimSpace(b.text("label"))
	if label == "" {
		label, ok = socialNames[b.text("service")]
		if !ok {
			label = humanize(b.text("service"))
		}
	}
	out = `<li><a href="` + esc(link) + `">` + esc(label) + "</a></li>"
end:
	return out
}

// writeListShortcodes adds the Hugo shortcodes the pages use, except one the
// site already has, which may hold the user's edits.
func (plan *Plan) writeListShortcodes(result *WriteResult) (err error) {
	var names []string
	var data []byte
	var exists bool
	var rel string

	for name := range plan.ListShortcodes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		rel = listShortcodesPath + name + ".html"
		exists, err = plan.file(rel).Exists()
		if err != nil {
			goto end
		}
		if exists {
			continue
		}
		data, err = listShortcodes.ReadFile("hugo/shortcodes/" + name + ".html")
		if err != nil {
			err = NewErr(ErrWritingFile, "file", rel, err)
			goto end
		}
		err = plan.writeOutput(result, rel, data)
		if err != nil {
			goto end
		}
	}
end:
	return err
}
