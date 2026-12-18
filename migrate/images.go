package migrate

// WordPress image alignment → classed HTML a theme can float.
//
// Posts set alignment several ways: align="left|right|center" (early
// WordPress and imports), class="alignleft|alignright|aligncenter|alignnone",
// inline style="float:…", and [caption align="…"]. Markdown cannot carry any
// of that, so aligned images are kept as HTML with WordPress's own align*
// classes and re-inserted after Markdown conversion.

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

var (
	reImgTag   = regexp.MustCompile(`(?is)(<a\b[^>]*>\s*)(<img\b[^>]*>)\s*</a>|()(<img\b[^>]*>)`)
	reAttr     = regexp.MustCompile(`(?is)([\w:-]+)\s*=\s*("[^"]*"|'[^']*'|[^\s"'>]+)`)
	reFloat    = regexp.MustCompile(`(?i)float\s*:\s*(left|right)`)
	reAlignCls = regexp.MustCompile(`(?i)\balign(left|right|center|none)\b`)
	reIMTok    = regexp.MustCompile(`XXIM(\d{4})XX`)
	reIMLine   = regexp.MustCompile(`(?m)^([ \t>]*)XXIM(\d{4})XX[ \t]*$`)
)

func attrs(tag string) (m map[string]string) {
	var v string

	m = map[string]string{}
	for _, a := range reAttr.FindAllStringSubmatch(tag, -1) {
		v = strings.Trim(a[2], `"'`)
		m[strings.ToLower(a[1])] = html.UnescapeString(v)
	}
	return m
}

// imgAlign returns left, right, center or none for block or floated images,
// or "" for images that belong inline in the text (icons, smilies, logos).
func imgAlign(a map[string]string) (align string) {
	var m []string
	var w int
	var err error

	m = reAlignCls.FindStringSubmatch(a["class"])
	if m != nil {
		align = strings.ToLower(m[1])
		goto end
	}
	m = reFloat.FindStringSubmatch(a["style"])
	if m != nil {
		align = strings.ToLower(m[1])
		goto end
	}
	switch strings.ToLower(a["align"]) {
	case "left", "right", "center":
		align = strings.ToLower(a["align"])
		goto end
	case "":
	default: // absmiddle, middle, bottom, top, baseline, texttop: inline
		goto end
	}
	if strings.Contains(a["src"], "smilies") || strings.Contains(a["class"], "wp-smiley") {
		goto end
	}
	w, err = strconv.Atoi(a["width"])
	if err == nil && w <= 64 {
		goto end
	}
	align = "none"
end:
	return align
}

func alignFromCaption(attr string) (align string) {
	var m []string

	align = "none"
	m = reAlignCls.FindStringSubmatch(attr)
	if m != nil {
		align = strings.ToLower(m[1])
	}
	return align
}

func esc(s string) string { return html.EscapeString(s) }

// imgHTML rebuilds an <img> (and its wrapping link) with only the attributes
// worth keeping and the class for its alignment.
func imgHTML(open, img, cls string) string {
	var a, la map[string]string
	var b strings.Builder
	var err error

	a = attrs(img)
	if open != "" {
		la = attrs(open)
		b.WriteString(`<a href="` + esc(la["href"]) + `"`)
		if la["title"] != "" {
			b.WriteString(` title="` + esc(la["title"]) + `"`)
		}
		b.WriteString(">")
	}
	b.WriteString(`<img src="` + esc(a["src"]) + `" alt="` + esc(a["alt"]) + `"`)
	if a["title"] != "" {
		b.WriteString(` title="` + esc(a["title"]) + `"`)
	}
	for _, k := range []string{"width", "height"} {
		_, err = strconv.Atoi(a[k])
		if err == nil {
			b.WriteString(" " + k + `="` + a[k] + `"`)
		}
	}
	if cls != "" {
		b.WriteString(` class="` + cls + `"`)
	}
	b.WriteString(` loading="lazy">`)
	if open != "" {
		b.WriteString("</a>")
	}
	return b.String()
}

// holdImages replaces every aligned or block image with an inline token.
func (c *converter) holdImages(h string) string {
	return reImgTag.ReplaceAllStringFunc(h, func(m string) string {
		var sm []string
		var open, img, align string

		sm = reImgTag.FindStringSubmatch(m)
		open, img = sm[1], sm[2]+sm[4]
		align = imgAlign(attrs(img))
		if align == "" {
			return m
		}
		c.imgs = append(c.imgs, c.rewriteLinks(imgHTML(open, img, "align"+align)))
		return fmt.Sprintf("XXIM%04dXX", len(c.imgs)-1)
	})
}

// restoreImages puts the held images back. A token alone on its line becomes
// its own paragraph so the image stays in the prose column.
func (c *converter) restoreImages(s string) string {
	s = reIMLine.ReplaceAllStringFunc(s, func(m string) string {
		var sm []string

		sm = reIMLine.FindStringSubmatch(m)
		return sm[1] + "<p>" + c.imgs[tokenIndex(sm[2])] + "</p>"
	})
	return reIMTok.ReplaceAllStringFunc(s, func(m string) string {
		return c.imgs[tokenIndex(m[4:8])]
	})
}
