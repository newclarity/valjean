package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	// reEmbedFigure is a Gutenberg embed block once its comments are gone:
	// the URL alone inside the block's wrapper.
	reEmbedFigure = regexp.MustCompile(`(?is)<figure\b[^>]*\bwp-block-embed\b[^>]*>\s*<div\b[^>]*>\s*(https?://[^\s<]+)\s*</div>\s*(?:<figcaption\b[^>]*>.*?</figcaption>\s*)?</figure>`)
	// reEmbedShortcode is the classic editor's [embed]URL[/embed].
	reEmbedShortcode = regexp.MustCompile(`(?is)\[embed\b[^\]]*\]\s*(https?://[^\s\[]+)\s*\[/embed\]`)
	reEmbedAttrs     = regexp.MustCompile(`(?i)^\[embed\b([^\]]*)\]`)
	// reBareURLLine is a URL alone on its line, perhaps in its own paragraph,
	// which WordPress turns into an embed.
	reBareURLLine = regexp.MustCompile(`(?im)^[ \t]*(?:<p>)?[ \t]*(https?://[^\s<>"]+)[ \t]*(?:</p>)?[ \t]*$`)

	reYouTube   = regexp.MustCompile(`(?i)^https?://(?:www\.|m\.)?(?:youtube\.com/(?:watch\?(?:.*&)?v=|embed/|shorts/|v/)|youtu\.be/)([A-Za-z0-9_-]{11})(?:[?&#/].*)?$`)
	reVimeo     = regexp.MustCompile(`(?i)^https?://(?:www\.)?vimeo\.com/(\d+)(?:[/?#].*)?$`)
	reX         = regexp.MustCompile(`(?i)^https?://(?:www\.|mobile\.)?(?:twitter|x)\.com/(\w+)/status(?:es)?/(\d+)(?:[/?#].*)?$`)
	reInstagram = regexp.MustCompile(`(?i)^https?://(?:www\.)?instagram\.com/(?:p|reel)/([\w-]+)/?(?:[?#].*)?$`)
	reGist      = regexp.MustCompile(`(?i)^https?://gist\.github\.com/(?:([\w-]+)/)?([0-9a-f]+)/?(?:[?#].*)?$`)
)

// convertEmbeds turns WordPress auto-embeds of YouTube, Vimeo, X (Twitter),
// Instagram and GitHub Gist URLs into Hugo shortcodes (a script tag for a
// gist, since Hugo dropped its gist shortcode). Any other URL is left alone.
func (c *converter) convertEmbeds(h string) string {
	replace := func(m, u string) string {
		var out string
		var ok bool

		out, ok = embedFor(u)
		if !ok {
			return m
		}
		return c.hold(out)
	}
	h = reEmbedFigure.ReplaceAllStringFunc(h, func(m string) string {
		u := reEmbedFigure.FindStringSubmatch(m)[1]
		out, ok := embedFor(u)
		if !ok {
			// An unknown provider: keep the URL as a line of its own.
			return "\n\n" + u + "\n\n"
		}
		return c.hold(out)
	})
	h = reEmbedShortcode.ReplaceAllStringFunc(h, func(m string) string {
		u := reEmbedShortcode.FindStringSubmatch(m)[1]
		out, ok := embedFor(u)
		if ok {
			out = c.hold(out)
		}
		if !ok {
			out = u
		}
		return c.extendOwn(shortcode{name: "embed", attrs: reEmbedAttrs.FindStringSubmatch(m)[1], content: u, source: m}, out)
	})
	return reBareURLLine.ReplaceAllStringFunc(h, func(m string) string {
		return replace(m, reBareURLLine.FindStringSubmatch(m)[1])
	})
}

// embedFor returns the Hugo markup that embeds u, if Hugo can embed it.
func embedFor(u string) (out string, ok bool) {
	var m []string

	u = strings.ReplaceAll(u, "&amp;", "&")
	m = reYouTube.FindStringSubmatch(u)
	if m != nil {
		out, ok = fmt.Sprintf("{{< youtube %s >}}", m[1]), true
		goto end
	}
	m = reVimeo.FindStringSubmatch(u)
	if m != nil {
		out, ok = fmt.Sprintf("{{< vimeo %s >}}", m[1]), true
		goto end
	}
	m = reX.FindStringSubmatch(u)
	if m != nil {
		out, ok = fmt.Sprintf(`{{< x user="%s" id="%s" >}}`, m[1], m[2]), true
		goto end
	}
	m = reInstagram.FindStringSubmatch(u)
	if m != nil {
		out, ok = fmt.Sprintf("{{< instagram %s >}}", m[1]), true
		goto end
	}
	m = reGist.FindStringSubmatch(u)
	if m != nil {
		out = "https://gist.github.com/" + m[2] + ".js"
		if m[1] != "" {
			out = "https://gist.github.com/" + m[1] + "/" + m[2] + ".js"
		}
		out, ok = `<script src="`+out+`"></script>`, true
	}
end:
	return out, ok
}
