package migrate

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	vjext "github.com/newclarity/valjean-ext"
)

// ShortcodePipeline runs the shortcode converters of Valjean's extensions.
type ShortcodePipeline interface {
	// Handles reports whether any converter wants to see a shortcode.
	Handles(name string) bool
	// Convert passes a shortcode through every converter that wants it. Its
	// errors say which converters failed; the rest still ran.
	Convert(context.Context, vjext.ShortcodeRequest) (ShortcodeOutput, []error)
}

// ShortcodeOutput is what a pipeline made of one shortcode.
type ShortcodeOutput struct {
	// Output is empty when nothing converted the shortcode.
	Output string
	// Format is vjext.MarkdownFormat or vjext.HTMLFormat.
	Format string
	// ChangedBy names the stages that changed Output, Valjean's own included.
	ChangedBy []string
}

// extended reports whether an extension changed the output.
func (o ShortcodeOutput) extended() bool {
	return slices.ContainsFunc(o.ChangedBy, func(name string) bool { return name != ownStage })
}

const (
	// ownStage names Valjean's own converter in a request's ChangedBy.
	ownStage = "valjean"
	// maxNesting is how deep shortcodes inside an extension's HTML are
	// converted, so one that returns itself comes to an end.
	maxNesting = 8
)

var (
	reXTTok  = regexp.MustCompile(`XXXT(\d{4,})XX`)
	reXTLine = regexp.MustCompile(`(?m)^([ \t>]*)XXXT(\d{4,})XX[ \t]*$`)
	// reBlockBefore and reBlockAfter find the edge of a line, a paragraph or a
	// block comment, on either side of a shortcode that stands alone.
	reBlockBefore = regexp.MustCompile(`(?i)(?:^|\n|<p\b[^>]*>|-->)[ \t]*$`)
	reBlockAfter  = regexp.MustCompile(`(?i)^[ \t]*(?:$|\n|</p>|<!--)`)
	reMDLink      = regexp.MustCompile(`(\]\()([^()\s]+)`)
	// reAttribute is WordPress's own pattern for shortcode attributes.
	reAttribute = regexp.MustCompile(`([\w-]+)\s*=\s*"([^"]*)"(?:\s|$)|([\w-]+)\s*=\s*'([^']*)'(?:\s|$)|([\w-]+)\s*=\s*([^\s'"]+)(?:\s|$)|"([^"]*)"(?:\s|$)|'([^']*)'(?:\s|$)|(\S+)(?:\s|$)`)
	reTagStart  = regexp.MustCompile(`^<[/!a-zA-Z]`)
	reOddSpace  = regexp.MustCompile(`[\x{00a0}\x{200b}]+`)
)

// extender is the converter's link to the extensions.
type extender struct {
	ctx      context.Context
	pipeline ShortcodePipeline
	post     vjext.Post
	texts    []string // XXXT token index → output
	// used counts the shortcodes each extension changed.
	used map[string]int
}

func (c *converter) extends(name string) bool {
	return c.ext != nil && c.ext.pipeline.Handles(name)
}

// extendShortcodes converts mediaShortcodes and the shortcodes that only
// extensions handle. One that nothing converts stays as it is, and so does one
// shown as code.
func (c *converter) extendShortcodes(h string, depth int) string {
	var b strings.Builder
	var code [][]int
	var pos int

	if c.ext == nil && c.planner == nil || depth > maxNesting {
		return h
	}
	code = codeSpans(h)
	for {
		var sc shortcode
		var out ShortcodeOutput
		var own string
		var keep func()
		var ok bool

		sc, ok = c.nextShortcode(h, pos, code)
		if !ok {
			break
		}
		own, keep = c.ownShortcode(sc)
		if c.extends(sc.name) {
			out = c.runPipeline(sc, own)
		}
		if keep != nil && (out.Output == "" || !out.extended()) {
			keep()
			if own == "" {
				b.WriteString(h[pos:sc.start])
				pos = sc.end
				continue
			}
		}
		if own != "" && (out.Output == "" || !out.extended()) {
			b.WriteString(h[pos:sc.start] + c.hold(own))
			pos = sc.end
			continue
		}
		if out.Output == "" {
			// Not converted: look inside it.
			b.WriteString(h[pos:sc.tagEnd])
			pos = sc.tagEnd
			continue
		}
		b.WriteString(h[pos:sc.start])
		pos = sc.end
		if out.Format == vjext.HTMLFormat {
			b.WriteString(c.extendShortcodes(out.Output, depth+1))
			continue
		}
		b.WriteString(c.holdOutput(out.Output, reBlockBefore.MatchString(h[:sc.start]) && reBlockAfter.MatchString(h[sc.end:])))
	}
	b.WriteString(h[pos:])
	return b.String()
}

// shortcode is one shortcode found in a post.
type shortcode struct {
	start, tagEnd, end int
	name, attrs        string
	content, source    string
}

// nextShortcode finds the first shortcode at or after pos that an extension
// or mediaShortcodes handles.
func (c *converter) nextShortcode(h string, pos int, code [][]int) (sc shortcode, ok bool) {
	var m []int

	for {
		m = reShortcode.FindStringSubmatchIndex(h[pos:])
		if m == nil {
			break
		}
		sc = shortcode{start: pos + m[0], tagEnd: pos + m[1], end: pos + m[1], name: h[pos+m[2] : pos+m[3]]}
		if m[4] >= 0 {
			sc.attrs = h[pos+m[4] : pos+m[5]]
		}
		pos = sc.tagEnd
		if convertedShortcodes[sc.name] || !c.extends(sc.name) && !c.converts(sc.name) || within(code, sc.start) || escaped(h, sc) || insideTag(h, sc.start) {
			continue
		}
		sc.findEnd(h, code)
		ok = true
		break
	}
	return sc, ok
}

// findEnd extends a shortcode to its closing tag, if it has one.
func (sc *shortcode) findEnd(h string, code [][]int) {
	var closing string
	var at, i int

	sc.source = h[sc.start:sc.end]
	if strings.HasSuffix(sc.source, "/]") {
		sc.attrs = strings.TrimSuffix(sc.attrs, "/")
		return
	}
	closing = "[/" + sc.name + "]"
	at = sc.tagEnd
	for {
		i = strings.Index(h[at:], closing)
		if i < 0 {
			return
		}
		at += i
		if !within(code, at) {
			break
		}
		at += len(closing)
	}
	sc.content = h[sc.tagEnd:at]
	sc.end = at + len(closing)
	sc.source = h[sc.start:sc.end]
}

// codeSpans finds the parts of a post whose text is never a shortcode.
func codeSpans(h string) (spans [][]int) {
	for _, re := range []*regexp.Regexp{reCodeSC, rePre, reCodeHTML, reWPBlock} {
		spans = append(spans, re.FindAllStringIndex(h, -1)...)
	}
	return spans
}

func within(spans [][]int, at int) (ok bool) {
	for _, s := range spans {
		if s[0] <= at && at < s[1] {
			ok = true
			break
		}
	}
	return ok
}

// escaped reports whether a tag is written [[name]], which WordPress shows as
// text.
func escaped(h string, sc shortcode) bool {
	return sc.start > 0 && h[sc.start-1] == '[' && sc.tagEnd < len(h) && h[sc.tagEnd] == ']'
}

// insideTag reports whether a position is in an HTML tag, such as in an
// attribute.
func insideTag(h string, at int) (ok bool) {
	var open int

	open = strings.LastIndexByte(h[:at], '<')
	if open <= strings.LastIndexByte(h[:at], '>') {
		goto end
	}
	// A less-than sign in the text opens no tag.
	ok = reTagStart.MatchString(h[open:])
end:
	return ok
}

// runPipeline sends one shortcode through the extensions. own is what
// Valjean's converter made of it, or empty.
func (c *converter) runPipeline(sc shortcode, own string) (out ShortcodeOutput) {
	var req vjext.ShortcodeRequest
	var errs []error

	req = vjext.ShortcodeRequest{
		Name:      sc.name,
		Content:   sc.content,
		Source:    sc.source,
		Output:    own,
		Format:    vjext.MarkdownFormat,
		ChangedBy: []string{},
		Post:      c.ext.post,
	}
	req.Attributes, req.Values = parseAttributes(sc.attrs)
	if own != "" {
		req.ChangedBy = []string{ownStage}
	}
	out, errs = c.ext.pipeline.Convert(c.ext.ctx, req)
	for _, err := range errs {
		c.warn("[%s]: %v", sc.name, err)
	}
	for _, name := range out.ChangedBy {
		if name != ownStage {
			c.ext.used[name]++
		}
	}
	return out
}

// extendOwn lets extensions change what Valjean made of a shortcode it
// converts itself. out may hold tokens; the extensions see the real text.
func (c *converter) extendOwn(sc shortcode, out string) string {
	var own string
	var res ShortcodeOutput

	if !c.extends(sc.name) {
		goto end
	}
	own = c.untoken(out)
	res = c.runPipeline(sc, own)
	if res.Output == "" || !res.extended() {
		goto end
	}
	if res.Format == vjext.HTMLFormat {
		out = res.Output
		goto end
	}
	out = c.holdOutput(res.Output, !strings.HasPrefix(out, "XXIM"))
end:
	return out
}

// extendFootnotes lets extensions change the definitions [footnotes] became.
func (c *converter) extendFootnotes(source, body string, defs []string) (out string, _ []string) {
	var own string
	var res ShortcodeOutput

	if !c.extends("footnotes") {
		goto end
	}
	own = c.restoreFn(strings.Join(defs, "\n\n"))
	res = c.runPipeline(shortcode{name: "footnotes", content: body, source: source}, own)
	if res.Output == "" || !res.extended() {
		goto end
	}
	defs = []string{res.Output}
	if res.Format == vjext.HTMLFormat {
		out, defs = res.Output, nil
	}
end:
	return out, defs
}

// untoken replaces the tokens in a converted shortcode with their text.
func (c *converter) untoken(s string) string {
	s = rePHInline.ReplaceAllStringFunc(s, func(m string) string {
		return c.blocks[tokenIndex(m[4:8])]
	})
	s = reIMTok.ReplaceAllStringFunc(s, func(m string) string {
		return c.imgs[tokenIndex(m[4:8])]
	})
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(strings.TrimPrefix(s, "<p>"), "</p>")
	return s
}

// holdOutput keeps an extension's Markdown out of the conversion, as a block
// of its own or inside a line.
func (c *converter) holdOutput(text string, block bool) (token string) {
	text = c.rewriteLinks(text)
	text = reMDLink.ReplaceAllStringFunc(text, func(m string) string {
		return "](" + c.rewrite(m[2:])
	})
	c.ext.texts = append(c.ext.texts, strings.Trim(text, "\n"))
	token = fmt.Sprintf("XXXT%04dXX", len(c.ext.texts)-1)
	if block {
		token = "\n\n<p>" + token + "</p>\n\n"
	}
	return token
}

// restoreOutput puts extensions' output into the finished Markdown. Output on
// a line of its own keeps the line's list or quote indentation.
func (c *converter) restoreOutput(s string) string {
	if c.ext == nil {
		return s
	}
	s = reXTLine.ReplaceAllStringFunc(s, func(m string) string {
		var sm, lines []string

		sm = reXTLine.FindStringSubmatch(m)
		lines = strings.Split(c.outputText(sm[2], m), "\n")
		for i := range lines {
			lines[i] = strings.TrimRight(sm[1]+lines[i], " \t")
		}
		return strings.Join(lines, "\n")
	})
	return reXTTok.ReplaceAllStringFunc(s, func(m string) string {
		return c.outputText(reXTTok.FindStringSubmatch(m)[1], m)
	})
}

// outputText is a token's text. A post can hold text that only looks like a
// token, which stays as it is.
func (c *converter) outputText(digits, token string) (text string) {
	var n int

	text = token
	n = tokenIndex(digits)
	if n < len(c.ext.texts) {
		text = c.ext.texts[n]
	}
	return text
}

// parseAttributes reads shortcode attributes as WordPress does.
func parseAttributes(s string) (named map[string]string, values []string) {
	named = map[string]string{}
	values = []string{}
	s = reOddSpace.ReplaceAllString(s, " ")
	for _, m := range reAttribute.FindAllStringSubmatch(strings.TrimSpace(s), -1) {
		switch {
		case m[1] != "":
			named[strings.ToLower(m[1])] = m[2]
		case m[3] != "":
			named[strings.ToLower(m[3])] = m[4]
		case m[5] != "":
			named[strings.ToLower(m[5])] = m[6]
		default:
			values = append(values, m[7]+m[8]+m[9])
		}
	}
	return named, values
}
