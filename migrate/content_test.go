package migrate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/newclarity/valjean/sitespec"
)

func convert(t *testing.T, src string) string {
	t.Helper()
	var warnings []string
	c := &converter{
		rewrite: mustHosts(t, "example.test").rewriteForTest,
		warn:    func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) },
	}
	out := c.convertContent(src)
	if len(warnings) > 0 {
		t.Errorf("warnings: %v", warnings)
	}
	return out
}

// rewriteForTest makes links to the test host site-relative.
func (h *hosts) rewriteForTest(u string) string {
	p := h.localPath(u)
	if p == "" {
		return u
	}
	return p
}

func TestConvertContent(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string // substrings the Markdown must contain
		not  []string // substrings it must not contain
	}{
		{
			name: "Gutenberg captioned image becomes a caption figure",
			src:  `<!-- wp:image -->` + "\n" + `<figure class="wp-block-image size-large"><img src="http://example.test/wp-content/uploads/a.png" alt="A" class="wp-image-10"/><figcaption>Cap <em>here</em></figcaption></figure>` + "\n" + `<!-- /wp:image -->`,
			want: []string{`<figure class="wp-caption alignnone"><img src="/wp-content/uploads/a.png"`, `<figcaption>Cap <em>here</em></figcaption></figure>`},
			not:  []string{"wp:image", "wp-block-image"},
		},
		{
			name: "Gutenberg floated caption stays inline",
			src:  `<figure class="wp-block-image alignright"><img src="/wp-content/uploads/b.png" alt=""><figcaption class="wp-element-caption">Right</figcaption></figure>`,
			want: []string{`<span class="wp-caption alignright">`, `<span class="wp-caption-text">Right</span>`},
		},
		{
			name: "empty paragraphs are dropped",
			src:  "<p>Already p.</p>\n<p>&nbsp;</p>\n<p> <br/> </p>\n<p>Second.</p>\n<p id=\"keep\">&nbsp;</p>",
			want: []string{"Already p.\n\nSecond.", `<a id="keep"></a>`},
			not:  []string{"\u00a0"},
		},
		{
			name: "style-only and empty spans are dropped",
			src:  `<span style="font-weight: 400;">Styled</span> and <span></span>empty <span class="a"> </span>spans.`,
			want: []string{"Styled and empty spans."},
			not:  []string{"<span"},
		},
		{
			name: "SyntaxHighlighter brush class and language shortcodes",
			src:  "<pre class=\"brush: php; gutter: true\">echo 1;</pre>\n\n[css]a { b: c }[/css]\n\n[sourcecode language=\"js\"]x()[/sourcecode]",
			want: []string{"```php\necho 1;\n```", "```css\na { b: c }\n```", "```javascript\nx()\n```"},
		},
		{
			name: "Crayon lang: class and shortcode",
			src:  "<pre class=\"lang:python decode:true\">print(1)</pre>\n\n[crayon lang=\"ruby\"]puts 1[/crayon]",
			want: []string{"```python\nprint(1)\n```", "```ruby\nputs 1\n```"},
		},
		{
			name: "Prism and highlight.js classes on code",
			src:  "<pre><code class=\"language-bash\">ls</code></pre>\n\n<pre class=\"wp-block-code\"><code class=\"lang-yaml\">a: 1</code></pre>",
			want: []string{"```bash\nls\n```", "```yaml\na: 1\n```"},
		},
		{
			name: "SyntaxHighlighter Gutenberg block keeps its language",
			src:  "<!-- wp:syntaxhighlighter/code {\"language\":\"sql\"} -->\n<pre class=\"wp-block-syntaxhighlighter-code\">select 1</pre>\n<!-- /wp:syntaxhighlighter/code -->",
			want: []string{"```sql\nselect 1\n```"},
		},
		{
			name: "read-more marker becomes Hugo's summary divider",
			src:  "Intro text.<!--more Keep reading-->Rest.\n\n<!--more-->Again.",
			want: []string{"Intro text.\n\n<!--more-->\n\nRest."},
			not:  []string{"Keep reading", "<!--more-->\n\nAgain"},
		},
		{
			name: "bare embed URLs become Hugo shortcodes",
			src:  "Watch:\n\nhttps://www.youtube.com/watch?v=dQw4w9WgXcQ\n\n<p>https://vimeo.com/76979871</p>\n\n[embed]https://gist.github.com/someone/abc123def[/embed]",
			want: []string{"{{< youtube dQw4w9WgXcQ >}}", "{{< vimeo 76979871 >}}", `<script src="https://gist.github.com/someone/abc123def.js"></script>`},
		},
		{
			name: "Gutenberg embed block becomes a shortcode",
			src:  `<!-- wp:embed -->` + "\n" + `<figure class="wp-block-embed is-type-rich"><div class="wp-block-embed__wrapper">` + "\nhttps://twitter.com/jack/status/20\n" + `</div></figure>` + "\n" + `<!-- /wp:embed -->`,
			want: []string{`{{< x user="jack" id="20" >}}`},
			not:  []string{"wp-block-embed"},
		},
		{
			name: "URLs that are not embeds or not alone stay as they are",
			src:  "https://example.org/page/\n\nSee https://www.youtube.com/watch?v=dQw4w9WgXcQ inline.\n\n<pre>https://youtu.be/dQw4w9WgXcQ</pre>",
			want: []string{"https://example.org/page/", "See https://www.youtube.com/watch?v=dQw4w9WgXcQ inline.", "```\nhttps://youtu.be/dQw4w9WgXcQ\n```"},
			not:  []string{"{{<"},
		},
		{
			name: "paragraphs from line breaks (autop)",
			src:  "First line.\n\nSecond <em>line</em>.",
			want: []string{"First line.\n\nSecond *line*."},
		},
		{
			name: "nbsp after a sentence becomes one space",
			src:  "One.&nbsp; Two.",
			want: []string{"One. Two."},
			not:  []string{"\u00a0"},
		},
		{
			name: "code shortcode keeps its text untouched",
			src:  "[code lang=\"go\"]\nif a < b && c > d {\n}\n[/code]",
			want: []string{"```go\nif a < b && c > d {\n}\n```"},
		},
		{
			name: "pre block with HTML entities",
			src:  "<pre class=\"language-php\">$a = '&lt;b&gt;';</pre>",
			want: []string{"```php\n$a = '<b>';\n```"},
		},
		{
			name: "links to the site become site-relative",
			src:  "<a href=\"https://www.example.test/about/\">About</a> and <a href=\"https://other.test/\">other</a>",
			want: []string{"[About](/about/)", "[other](https://other.test/)"},
		},
		{
			name: "caption keeps WordPress classes",
			src:  "[caption id=\"x\" align=\"alignleft\" width=\"100\"]<img src=\"http://example.test/a.png\" alt=\"A\" /> Caption text[/caption]",
			want: []string{"wp-caption alignleft", "src=\"/a.png\"", "<span class=\"wp-caption-text\">Caption text</span>"},
		},
		{
			name: "Gutenberg block comments are dropped",
			src:  "<!-- wp:paragraph -->\n<p>Block text.</p>\n<!-- /wp:paragraph -->",
			want: []string{"Block text."},
			not:  []string{"wp:paragraph"},
		},
		{
			name: "iframes are kept as HTML",
			src:  "<iframe src=\"https://video.test/embed/1\"></iframe>",
			want: []string{"<iframe src=\"https://video.test/embed/1\"></iframe>"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := convert(t, tt.src)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("output lacks %q:\n%s", w, got)
				}
			}
			for _, n := range tt.not {
				if strings.Contains(got, n) {
					t.Errorf("output has %q:\n%s", n, got)
				}
			}
		})
	}
}

func TestDecodeEntities(t *testing.T) {
	for in, want := range map[string]string{
		"It&amp;#8217;s":     "It\u2019s",
		"AT&amp;T":           "AT&T",
		"Plain &amp; simple": "Plain & simple",
		"&lt;b&gt;":          "<b>",
	} {
		if got := decodeEntities(in); got != want {
			t.Errorf("decodeEntities(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFindShortcodes(t *testing.T) {
	p := &planner{plan: &Plan{}}
	e := &planned{site: &SitePlan{Spec: &sitespec.Spec{Key: "s"}}, path: "/a/"}
	p.findShortcodes(e, `[gallery ids="1,2"] [caption]x[/caption] [contact-form-7 id="9"/] [gallery]
<code>[notashortcode]</code> [code]x = [y][/code] [Capital] the [sic] word [in] prose, [the cross]
[toc]
<p>[columns]</p>
[quote]q[/quote]`)
	var got []string
	for _, sc := range p.plan.Shortcodes {
		got = append(got, fmt.Sprintf("%s:%d", sc.Name, sc.Uses))
	}
	want := "columns:1,contact-form-7:1,gallery:2,quote:1,toc:1"
	if strings.Join(got, ",") != want {
		t.Errorf("shortcodes = %v, want %s", got, want)
	}
}

func TestUnknownCodeClassWarns(t *testing.T) {
	var warnings []string
	c := &converter{
		rewrite: mustHosts(t, "example.test").rewriteForTest,
		warn:    func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) },
	}
	c.convertContent(`<pre class="wp-block-code">a</pre><pre class="mystery-hl">b</pre><pre class="brush:php">c</pre>`)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "mystery-hl") {
		t.Errorf("warnings = %q, want one naming mystery-hl", warnings)
	}
}

func TestThreaded(t *testing.T) {
	in := []Comment{
		{ID: 1}, {ID: 2}, {ID: 3, Parent: 1}, {ID: 4, Parent: 3}, {ID: 5, Parent: 99},
		{ID: 6, Parent: 1}, {ID: 7, Parent: 8}, {ID: 8, Parent: 7},
	}
	var got []string
	for _, c := range threaded(in) {
		got = append(got, fmt.Sprintf("%d:%d", c.ID, c.Depth))
	}
	want := "1:0,3:1,4:2,6:1,2:0,5:0,7:0,8:1"
	if strings.Join(got, ",") != want {
		t.Errorf("threaded = %s, want %s", strings.Join(got, ","), want)
	}
}
