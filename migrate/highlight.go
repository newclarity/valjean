package migrate

import (
	"regexp"
	"strings"
)

// codeTags are the shortcodes that wrap code: the generic ones, then
// SyntaxHighlighter Evolved's language tags, which name the language.
var codeTags = []string{
	"code", "sourcecode", "pre-code", "crayon",
	"php", "js", "javascript", "jscript", "css", "html", "xhtml", "xml", "xslt",
	"sql", "bash", "shell", "python", "py", "ruby", "rails", "perl", "pl",
	"java", "javafx", "csharp", "c-sharp", "cpp", "vb", "vbnet", "powershell",
	"ps", "plain", "text", "diff", "patch", "scala", "groovy", "erlang",
	"delphi", "pascal", "yaml", "objc", "go", "swift", "kotlin", "json",
}

// genericCodeTags name no language themselves.
var genericCodeTags = map[string]bool{"code": true, "sourcecode": true, "pre-code": true, "crayon": true}

var (
	reCodeSC = regexp.MustCompile(`(?s)\[(` + strings.Join(quoteAll(codeTags), "|") + `)((?:\s[^\]]*)?)\](.*?)\[/(?:` + strings.Join(quoteAll(codeTags), "|") + `)\]`)
	// reLangClass finds a language in a class: Prism and highlight.js
	// (language-x, lang-x), SyntaxHighlighter (brush: x) and Crayon (lang:x).
	reLangClass = regexp.MustCompile(`(?i)class\s*=\s*["'][^"']*?(?:\blanguage-|\blang-|\bbrush:\s*|\blang:)([\w+#-]+)`)
	// reClassAttr is an element's class list.
	reClassAttr = regexp.MustCompile(`(?i)\bclass\s*=\s*["']([^"']*)["']`)
	// reSHBlock is SyntaxHighlighter's Gutenberg block, whose language is
	// only in the block comment.
	reSHBlock = regexp.MustCompile(`(?is)<!--\s*wp:syntaxhighlighter/code\s*(\{.*?\})?\s*-->\s*<pre\b`)
	reSHLang  = regexp.MustCompile(`"language"\s*:\s*"([\w+#-]+)"`)
)

func quoteAll(ss []string) (out []string) {
	for _, s := range ss {
		out = append(out, regexp.QuoteMeta(s))
	}
	return out
}

// neutralClasses say nothing about a code block's language.
var neutralClasses = map[string]bool{
	"wp-block-code": true, "wp-block-preformatted": true, "wp-block-verse": true,
	"wp-block-syntaxhighlighter-code": true, "prettyprint": true, "linenums": true,
	"hljs": true, "notranslate": true, "code": true, "highlight": true,
}

// langAliases maps highlighter names to ones Hugo's highlighter knows.
var langAliases = map[string]string{
	"plain": "", "text": "", "none": "",
	"vb": "vbnet", "js": "javascript", "jscript": "javascript",
	"c-sharp": "csharp", "c#": "csharp", "shell": "bash", "py": "python",
	"pl": "perl", "ps": "powershell", "xhtml": "html", "rails": "ruby",
	"patch": "diff", "javafx": "java",
}

// normalizeLang lowercases a highlighter's language name and maps aliases.
func normalizeLang(lang string) string {
	var alias string
	var ok bool

	lang = strings.ToLower(lang)
	alias, ok = langAliases[lang]
	if ok {
		lang = alias
	}
	return lang
}

// syntaxHighlighterBlocks moves the language of SyntaxHighlighter's
// Gutenberg block from its comment onto the <pre>, before comments go.
func syntaxHighlighterBlocks(h string) string {
	return reSHBlock.ReplaceAllStringFunc(h, func(m string) (out string) {
		var l []string

		out = "<pre"
		l = reSHLang.FindStringSubmatch(m)
		if l != nil {
			out = `<pre lang="` + l[1] + `"`
		}
		return out
	})
}

// unknownCodeClass returns the classes of a <pre> or its <code> that may
// name a language valjean did not recognize, or "".
func unknownCodeClass(attrs string) (classes string) {
	var unknown []string

	for _, m := range reClassAttr.FindAllStringSubmatch(attrs, -1) {
		for _, cls := range strings.Fields(m[1]) {
			if neutralClasses[strings.ToLower(cls)] {
				continue
			}
			unknown = append(unknown, cls)
		}
	}
	return strings.Join(unknown, " ")
}

// reCodeOpen is the first <code> tag inside a <pre>.
var reCodeOpen = regexp.MustCompile(`(?i)^\s*<code\b[^>]*>`)

// firstCodeTag returns a <pre>'s leading <code> tag, where Prism and
// highlight.js put the language class.
func firstCodeTag(inner string) string {
	return reCodeOpen.FindString(inner)
}

// reportCodeClass warns about a code block whose classes may name a
// language that valjean did not recognize.
func (c *converter) reportCodeClass(attrs string) {
	var classes string

	classes = unknownCodeClass(attrs)
	if classes != "" && c.warn != nil {
		c.warn(`code block class "` + classes + `" names no language valjean knows; fence left without one unless guessed`)
	}
}
