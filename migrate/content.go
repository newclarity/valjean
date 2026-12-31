package migrate

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	md "github.com/JohannesKaufmann/html-to-markdown/v2"
)

// converter turns one post's WordPress HTML into Markdown. Parts Markdown
// cannot express (code blocks, captions, embeds, tables, aligned images,
// in-page anchors) are held as tokens while the rest is converted, then put
// back.
type converter struct {
	// rewrite maps a link or image URL to its new form.
	rewrite func(string) string
	// warn records a problem with this post's content.
	warn    func(format string, args ...any)
	blocks  []string // placeholder index → replacement Markdown/HTML
	fns     []string // footnote ids
	imgs    []string // held aligned images (inline tokens)
	anchors []string // XXAN token index → raw HTML anchor
	notes   []string // ids of old footnotes that get a link back
	// ext is the extensions' shortcode converters, nil without any.
	ext *extender
	// unconverted is the post once extensions have taken their shortcodes out.
	unconverted string
	// planner, entry and mapper give the site around the post, for what shows
	// more than its own text. All are nil without a site.
	planner *planner
	entry   *planned
	mapper  *termMapper
}

var (
	reWPBlock = regexp.MustCompile(`<!--\s*/?wp:[^>]*-->`)
	// reEmptyP is a paragraph holding nothing but spaces and line breaks.
	reEmptyP = regexp.MustCompile(`(?i)<p\b([^>]*)>(?:\s|&nbsp;|&#0*160;|&#x0*a0;|\x{00A0}|<br\s*/?>)*</p>`)
	// reLink is a link with its attributes and content.
	reLink   = regexp.MustCompile(`(?is)<a(\s[^>]*)?>(.*?)</a>`)
	reIDAttr = regexp.MustCompile(`(?i)\b(?:id|name)\s*=`)
	// reMore is WordPress's read-more marker, which may carry link text.
	reMore = regexp.MustCompile(`(?i)<!--more\b.*?-->`)
	// reFigCaption is a Gutenberg image block with a caption.
	reFigCaption = regexp.MustCompile(`(?is)<figure\b([^>]*)>\s*((?:<a\b[^>]*>)?\s*<img\b[^>]*>\s*(?:</a>)?)\s*<figcaption\b[^>]*>(.*?)</figcaption>\s*</figure>`)
	rePre        = regexp.MustCompile(`(?is)<pre([^>]*)>(.*?)</pre>`)
	reLangAttr   = regexp.MustCompile(`(?i)\blang(?:uage)?\s*=\s*["']?([\w+#-]+)`)
	reLineAttr   = regexp.MustCompile(`(?i)\bline\s*=\s*["']?(\d+)`)
	reFootnotes  = regexp.MustCompile(`(?s)\[footnotes\](.*?)\[/footnotes\]`)
	reFnDef      = regexp.MustCompile(`(?m)^\s*\[\^([\w-]+)\]:\s*`)
	reFnRef      = regexp.MustCompile(`\[\^([\w-]+)\]`)
	reCaption    = regexp.MustCompile(`(?s)\[(?:wp_)?caption(\s[^\]]*)?\](.*?)\[/(?:wp_)?caption\]`)
	reImgOrLink  = regexp.MustCompile(`(?s)^\s*((?:<a[^>]*>)?\s*<img[^>]*>\s*(?:</a>)?)(.*)$`)
	reRaw        = regexp.MustCompile(`(?is)<(iframe|object|embed|script|table|details|video|audio|form|dl)\b.*?</(?:iframe|object|embed|script|table|details|video|audio|form|dl)>`)
	reBlankLn    = regexp.MustCompile(`\n\s*\n`)
	reNbspSpace  = regexp.MustCompile(`(?:&nbsp;|\x{00A0})[ \t]+|[ \t]+(?:&nbsp;|\x{00A0})`)
	reManyNL     = regexp.MustCompile(`\n{3,}`)
	rePH         = regexp.MustCompile(`(?m)^([ \t>]*)XXPH(\d{4})XX[ \t]*$`)
	rePHInline   = regexp.MustCompile(`XXPH(\d{4})XX`)
	reFNTok      = regexp.MustCompile(`XXFN(\d{3})XX`)
	reTags       = regexp.MustCompile(`(?s)<[^>]*>`)
	reBr         = regexp.MustCompile(`(?i)<br\s*/?>`)
	reAttrURL    = regexp.MustCompile(`(?i)(\s(?:href|src)\s*=\s*)(["'])([^"']*)(["'])`)
	rePHPCode    = regexp.MustCompile(`\$\w+\s*=|function\s+\w+\s*\(.*\)\s*\{|add_(action|filter)\(`)
	reGoCode     = regexp.MustCompile(`(?m)^package \w+|func \w+\(|:= |err != nil`)
	reHTMLCode   = regexp.MustCompile(`(?m)^\s*<\?xml|^\s*<[a-zA-Z][\w:-]*[\s>]`)
	reSQLCode    = regexp.MustCompile(`(?i)^\s*(select|insert|update|create table)\b`)
)

// convertContent turns post_content into Markdown.
func (c *converter) convertContent(src string) (out string) {
	var h string
	var fnDefs []string
	var gutenberg bool

	h = strings.ReplaceAll(src, "\r\n", "\n")
	h = c.expandPatterns(h, 0)
	h = c.convertBlocks(h)
	// Extensions first, so they get a shortcode's content as it was.
	h = c.extendShortcodes(h, 0)
	c.unconverted = h
	gutenberg = strings.Contains(h, "<!-- wp:")
	h = syntaxHighlighterBlocks(h)
	h = reWPBlock.ReplaceAllString(h, "")
	// A captioned image block becomes a [caption], so both editors' captions
	// come out the same.
	h = reFigCaption.ReplaceAllString(h, `[caption $1]$2 $3[/caption]`)

	// Code blocks first: their contents must not be touched by anything else.
	h = reCodeSC.ReplaceAllStringFunc(h, c.codeShortcode)
	h = rePre.ReplaceAllStringFunc(h, c.preBlock)
	h = c.moreDivider(h)
	// Embeds next, so a URL alone in a code block stays text.
	h = c.convertEmbeds(h)
	// "&nbsp; " after a sentence is an editor artifact; one space reads the same.
	h = reNbspSpace.ReplaceAllString(h, " ")
	h = dropEmptyParagraphs(h)
	h = c.keepAnchors(h)
	h = unwrapDeadLinks(h)
	h, fnDefs = c.footnotes(h)
	h = c.fnRefs(h)
	h = reCaption.ReplaceAllStringFunc(h, c.caption)
	h = reRaw.ReplaceAllStringFunc(h, func(m string) string {
		return c.hold(collapse(c.rewriteLinks(m)))
	})
	h = c.holdImages(h)
	if !gutenberg {
		h = autop(h)
	}
	h = c.rewriteLinks(h)
	out = c.toMarkdown(h)
	out = c.restoreImages(out)
	out = c.restoreBlocks(out)
	out = c.restoreFn(out)
	if len(fnDefs) > 0 {
		out += "\n\n" + c.restoreFn(strings.Join(fnDefs, "\n\n"))
	}
	out = c.restoreAnchors(out)
	out = reManyNL.ReplaceAllString(out, "\n\n")
	out = c.restoreOutput(out)
	return strings.TrimSpace(out)
}

func (c *converter) hold(s string) string {
	c.blocks = append(c.blocks, s)
	return fmt.Sprintf("\n\n<p>XXPH%04dXX</p>\n\n", len(c.blocks)-1)
}

// codeShortcode converts [code], [php], [sourcecode] and [pre-code].
func (c *converter) codeShortcode(m string) string {
	var sm, l, pm []string
	var lang, inner string

	sm = reCodeSC.FindStringSubmatch(m)
	if !genericCodeTags[sm[1]] {
		lang = sm[1]
	}
	l = reLangAttr.FindStringSubmatch(sm[2])
	if l != nil {
		lang = l[1]
	}
	inner = sm[3]
	pm = rePre.FindStringSubmatch(inner)
	if pm != nil {
		inner = pm[2]
	}
	return c.extendOwn(shortcode{name: sm[1], attrs: sm[2], content: sm[3], source: m}, c.hold(fence(codeText(inner, true), lang, 0)))
}

// preBlock converts <pre> to a fenced code block, keeping its language and
// starting line number when the markup names them.
func (c *converter) preBlock(m string) string {
	var sm, l []string
	var lang, code string
	var start int
	var err error

	sm = rePre.FindStringSubmatch(m)
	l = reLangAttr.FindStringSubmatch(sm[1])
	if l == nil {
		l = reLangClass.FindStringSubmatch(sm[1] + firstCodeTag(sm[2]))
	}
	if l != nil {
		lang = l[1]
	}
	if l == nil {
		c.reportCodeClass(sm[1] + firstCodeTag(sm[2]))
	}
	l = reLineAttr.FindStringSubmatch(sm[1])
	if l != nil {
		start, err = strconv.Atoi(l[1])
		if err != nil {
			start = 0
		}
	}
	code = codeText(sm[2], false)
	if lang == "" {
		lang = guessLang(code)
	}
	return c.hold(fence(code, lang, start))
}

// footnotes turns [footnotes] [^id]: text [/footnotes] into Goldmark
// footnote definitions, returned for appending at the end.
func (c *converter) footnotes(h string) (out string, fnDefs []string) {
	out = reFootnotes.ReplaceAllStringFunc(h, func(m string) string {
		var body, id, text, mdText, out string
		var defs []string
		var idx [][]int
		var end int

		body = reFootnotes.FindStringSubmatch(m)[1]
		idx = reFnDef.FindAllStringSubmatchIndex(body, -1)
		for k, ix := range idx {
			end = len(body)
			if k+1 < len(idx) {
				end = idx[k+1][0]
			}
			id = body[ix[2]:ix[3]]
			text = c.fnRefs(strings.TrimSpace(body[ix[1]:end]))
			mdText = c.toMarkdown(c.rewriteLinks(autop(text)))
			mdText = strings.ReplaceAll(strings.TrimSpace(mdText), "\n\n", "\n\n    ")
			defs = append(defs, "[^"+id+"]: "+mdText)
		}
		out, defs = c.extendFootnotes(m, body, defs)
		fnDefs = append(fnDefs, defs...)
		return out
	})
	return out, fnDefs
}

// caption turns [caption]<img> text[/caption] into a <figure>, or into an
// inline floated figure when the caption is aligned left or right.
func (c *converter) caption(m string) (out string) {
	var cm, im, t []string
	var inner, fig, img, align, name string
	var a map[string]string

	name = "caption"
	if strings.HasPrefix(m, "[wp_") {
		name = "wp_caption"
	}
	cm = reCaption.FindStringSubmatch(m)
	inner = cm[2]
	fig = inner
	im = reImgOrLink.FindStringSubmatch(inner)
	if im == nil {
		out = c.hold(collapse(c.rewriteLinks(fig)))
		goto end
	}
	img = strings.TrimSpace(im[1])
	// WordPress before 3.4 kept the caption's text in an attribute.
	a, _ = parseAttributes(cm[1])
	if a["caption"] != "" {
		im[2] = a["caption"]
	}
	t = reImgTag.FindStringSubmatch(img)
	if t != nil {
		img = imgHTML(t[1], t[2]+t[4], "")
	}
	align = alignFromCaption(cm[1])
	if align == "left" || align == "right" {
		// Floated: keep it inline so the paragraph it sits in stays whole.
		c.imgs = append(c.imgs, c.rewriteLinks(`<span class="wp-caption align`+align+`">`+img+
			`<span class="wp-caption-text">`+strings.TrimSpace(im[2])+`</span></span>`))
		out = fmt.Sprintf("XXIM%04dXX", len(c.imgs)-1)
		goto end
	}
	fig = `<figure class="wp-caption align` + align + `">` + img + "<figcaption>" + strings.TrimSpace(im[2]) + "</figcaption></figure>"
	out = c.hold(collapse(c.rewriteLinks(fig)))
end:
	return c.extendOwn(shortcode{name: name, attrs: cm[1], content: cm[2], source: m}, out)
}

// restoreBlocks puts held blocks back, keeping list/blockquote indentation.
func (c *converter) restoreBlocks(s string) string {
	s = rePH.ReplaceAllStringFunc(s, func(m string) string {
		var sm, lines []string

		sm = rePH.FindStringSubmatch(m)
		lines = strings.Split(c.blocks[tokenIndex(sm[2])], "\n")
		for i := range lines {
			lines[i] = strings.TrimRight(sm[1]+lines[i], " \t")
		}
		return strings.Join(lines, "\n")
	})
	return rePHInline.ReplaceAllStringFunc(s, func(m string) string {
		return "\n\n" + c.blocks[tokenIndex(m[4:8])] + "\n\n"
	})
}

func (c *converter) fnRefs(h string) string {
	return reFnRef.ReplaceAllStringFunc(h, func(m string) string {
		c.fns = append(c.fns, reFnRef.FindStringSubmatch(m)[1])
		return fmt.Sprintf("XXFN%03dXX", len(c.fns)-1)
	})
}

func (c *converter) restoreFn(s string) string {
	return reFNTok.ReplaceAllStringFunc(s, func(m string) string {
		return "[^" + c.fns[tokenIndex(m[4:7])] + "]"
	})
}

func (c *converter) toMarkdown(h string) (out string) {
	var err error

	out, err = md.ConvertString(h)
	if err != nil {
		c.warn("markdown conversion failed, kept HTML: %v", err)
		out = h
	}
	return out
}

// rewriteLinks rewrites every href and src in an HTML fragment.
func (c *converter) rewriteLinks(h string) string {
	return reAttrURL.ReplaceAllStringFunc(h, func(m string) string {
		var sm []string

		sm = reAttrURL.FindStringSubmatch(m)
		return sm[1] + sm[2] + c.rewrite(sm[3]) + sm[4]
	})
}

// tokenIndex parses a token's digits; tokens are always well formed.
func tokenIndex(digits string) (n int) {
	var err error

	n, err = strconv.Atoi(digits)
	if err != nil {
		n = 0
	}
	return n
}

// codeText turns the inside of a <pre> into plain source text.
func codeText(inner string, shortcode bool) (s string) {
	s = reBr.ReplaceAllString(inner, "\n")
	if !shortcode || strings.Contains(s, "<code") || strings.Contains(s, "<span") {
		s = reTags.ReplaceAllString(s, "")
	}
	s = html.UnescapeString(html.UnescapeString(s))
	s = strings.ReplaceAll(s, " ", " ")
	s = strings.Trim(s, "\n")
	return strings.TrimRight(s, " \t\n")
}

// guessLang names the language of an unlabeled code block when it is obvious.
func guessLang(code string) (lang string) {
	switch {
	case strings.Contains(code, "<?php"), rePHPCode.MatchString(code):
		lang = "php"
	case reGoCode.MatchString(code):
		lang = "go"
	case reHTMLCode.MatchString(code):
		lang = "html"
	case reSQLCode.MatchString(code):
		lang = "sql"
	}
	return lang
}

// fence wraps code in a Markdown code fence long enough not to clash with it.
func fence(code, lang string, start int) string {
	var ticks, info string

	lang = normalizeLang(lang)
	ticks = "```"
	for strings.Contains(code, ticks) {
		ticks += "`"
	}
	info = lang
	if start > 1 {
		if info == "" {
			info = "text"
		}
		info += fmt.Sprintf(" {linenostart=%d}", start)
	}
	return ticks + info + "\n" + code + "\n" + ticks
}

func collapse(s string) string { return reBlankLn.ReplaceAllString(s, "\n") }

func stripTags(s string) string { return reTags.ReplaceAllString(s, "") }

// moreDivider keeps the first <!--more--> as Hugo's summary divider, on a
// line of its own; any later one means nothing to Hugo and is dropped.
func (c *converter) moreDivider(h string) string {
	var n int

	return reMore.ReplaceAllStringFunc(h, func(string) (out string) {
		n++
		if n == 1 {
			out = "\n\n" + c.hold("<!--more-->") + "\n\n"
		}
		return out
	})
}

// dropEmptyParagraphs removes paragraphs that hold only spaces and line
// breaks, keeping one with an id, which links may point at.
func dropEmptyParagraphs(h string) string {
	return reEmptyP.ReplaceAllStringFunc(h, func(m string) (out string) {
		if reIDAttr.MatchString(reEmptyP.FindStringSubmatch(m)[1]) {
			out = m
		}
		return out
	})
}

// unwrapDeadLinks keeps only the text of an <a> with no href, such as a
// button nobody gave a link, which would become a link to its own page.
func unwrapDeadLinks(h string) string {
	return reLink.ReplaceAllStringFunc(h, func(m string) (out string) {
		var sm []string

		out = m
		sm = reLink.FindStringSubmatch(m)
		if !reHrefAtt.MatchString(sm[1]) {
			out = sm[2]
		}
		return out
	})
}

// decodeEntities decodes HTML entities in plain text such as a title, twice:
// imports often double-encode them, leaving "&amp;#8217;" for "’".
func decodeEntities(s string) string {
	return html.UnescapeString(html.UnescapeString(s))
}

// ---------------------------------------------------------------- wpautop

var (
	blockTags    = `table|thead|tbody|tfoot|caption|col|colgroup|tr|td|th|div|dl|dd|dt|ul|ol|li|pre|form|map|area|blockquote|address|math|style|p|h[1-6]|hr|fieldset|legend|section|article|aside|hgroup|header|footer|nav|figure|figcaption|details|menu|summary|center|iframe|object|embed|script|noscript`
	reBlockOpen  = regexp.MustCompile(`(?i)(<(?:` + blockTags + `)(?:[\s/>]))`)
	reBlockClose = regexp.MustCompile(`(?i)(</(?:` + blockTags + `)>)`)
	reStartBlock = regexp.MustCompile(`(?i)^(?:<(?:` + blockTags + `)[\s/>]|</(?:` + blockTags + `)>)`)
)

// autop is a simplified port of WordPress's wpautop(): blank-line separated
// runs of text that do not start with a block-level tag become <p>, and lone
// newlines inside them become <br>.
func autop(s string) (out string) {
	var b strings.Builder
	var t string

	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.TrimSpace(s) == "" {
		goto end
	}
	s = reBlockOpen.ReplaceAllString(s, "\n\n$1")
	s = reBlockClose.ReplaceAllString(s, "$1\n\n")
	for _, chunk := range reBlankLn.Split(s, -1) {
		t = strings.TrimSpace(chunk)
		if t == "" {
			continue
		}
		if reStartBlock.MatchString(t) {
			b.WriteString(t + "\n\n")
			continue
		}
		b.WriteString("<p>" + strings.ReplaceAll(t, "\n", "<br />\n") + "</p>\n\n")
	}
	out = b.String()
end:
	return out
}
