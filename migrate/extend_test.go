package migrate

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	vjext "github.com/newclarity/valjean-ext"
)

// fakePipeline holds one converter per shortcode.
type fakePipeline map[string]func(vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error)

func (p fakePipeline) Handles(name string) bool {
	return p[name] != nil
}

func (p fakePipeline) Convert(_ context.Context, req vjext.ShortcodeRequest) (ShortcodeOutput, []error) {
	out := ShortcodeOutput{Output: req.Output, Format: req.Format, ChangedBy: req.ChangedBy}
	resp, err := p[req.Name](req)
	if err != nil {
		return out, []error{err}
	}
	if resp.Changed {
		out = ShortcodeOutput{Output: resp.Output, Format: resp.Format, ChangedBy: append(req.ChangedBy, "fake")}
	}
	return out, nil
}

func markdown(text string) func(vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) {
	return func(vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) {
		return vjext.Markdown(text), nil
	}
}

func htmlFunc(f func(vjext.ShortcodeRequest) string) func(vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) {
	return func(req vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) {
		return vjext.HTML(f(req)), nil
	}
}

func convertWith(t *testing.T, p fakePipeline, src string) (out string, c *converter, warnings []string) {
	t.Helper()
	c = &converter{
		rewrite: mustHosts(t, "example.test").rewriteForTest,
		warn:    func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) },
		ext:     &extender{ctx: t.Context(), pipeline: p, post: vjext.Post{ID: 7, Type: "post"}, used: map[string]int{}},
	}
	out = c.convertContent(src)
	return out, c, warnings
}

func TestExtendContent(t *testing.T) {
	pipeline := fakePipeline{
		"video":   markdown("{{< video src=\"a_b*c.mp4\" >}}"),
		"block":   markdown("| a | b |\n|---|---|\n| 1 | 2 |"),
		"link":    markdown("[x](http://example.test/about/) and http://other.test/"),
		"wrap":    htmlFunc(func(r vjext.ShortcodeRequest) string { return "<strong>" + r.Content + "</strong>" }),
		"forever": htmlFunc(func(r vjext.ShortcodeRequest) string { return "again [forever]" }),
		"none":    func(vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) { return vjext.Unchanged(), nil },
	}
	for _, tt := range []struct {
		name, src, want string
	}{
		{"alone in a paragraph", "Before.\n\n[video a=1]\n\nAfter.", "Before.\n\n{{< video src=\"a_b*c.mp4\" >}}\n\nAfter."},
		{"inside a sentence", "See [video /] here.", "See {{< video src=\"a_b*c.mp4\" >}} here."},
		{"in a Gutenberg block", "<!-- wp:shortcode -->\n[video]\n<!-- /wp:shortcode -->\n\n<!-- wp:paragraph -->\n<p>After.</p>\n<!-- /wp:paragraph -->", "{{< video src=\"a_b*c.mp4\" >}}\n\nAfter."},
		{"many lines", "Before.\n\n[block][/block]\n\nAfter.", "Before.\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nAfter."},
		{"many lines in a quote", "<blockquote><p>[block]</p></blockquote>", "> | a | b |\n> |---|---|\n> | 1 | 2 |"},
		{"links to the old site", "[link]", "[x](/about/) and http://other.test/"},
		{"HTML is converted", "A [wrap]b[/wrap] c.", "A **b** c."},
		{"HTML with a shortcode in it", "A [wrap]b [video] c[/wrap] d.", "A **b {{< video src=\"a_b*c.mp4\" >}} c** d."},
		{"inside one that isn't converted", "[none][video][/none]", "[none]{{< video src=\"a_b*c.mp4\" >}}[/none]"},
		{"after a less-than sign", "1 < 2 [video]", `1 < 2 {{< video src="a_b*c.mp4" >}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, _, warnings := convertWith(t, pipeline, tt.src)
			got = strings.ReplaceAll(strings.ReplaceAll(got, `\[`, "["), `\]`, "]")
			got = strings.ReplaceAll(got, "&lt;", "<")
			if got != tt.want || len(warnings) > 0 {
				t.Errorf("got:\n%s\nwant:\n%s\nwarnings %q", got, tt.want, warnings)
			}
		})
	}
	for name, src := range map[string]string{
		"code element":   "Use <code>[video]</code> now.",
		"pre":            "<pre>[video]</pre>",
		"code shortcode": "[php]echo '[video]';[/php]",
		"escaped":        "Type [[video]] to add one.",
		"attribute":      `<a href="http://other.test/" title="[video]">x</a>`,
		"other name":     "[videos]",
	} {
		t.Run("left alone: "+name, func(t *testing.T) {
			got, c, _ := convertWith(t, pipeline, src)
			if strings.Contains(got, "{{<") || !strings.Contains(got, "video") || len(c.ext.used) != 0 {
				t.Errorf("got %q, used %v", got, c.ext.used)
			}
		})
	}
	t.Run("ends on endless nesting", func(t *testing.T) {
		got, _, _ := convertWith(t, pipeline, "[forever]")
		if strings.Count(got, "again") != maxNesting+1 {
			t.Errorf("got %q", got)
		}
	})
}

// Text that only looks like a token must survive.
func TestExtendKeepsTokenLikeText(t *testing.T) {
	got, _, _ := convertWith(t, fakePipeline{"video": markdown("V")}, "XXXT0009XX\n\n[video]")
	if got != "XXXT0009XX\n\nV" {
		t.Errorf("got %q", got)
	}
}

func TestExtendOwn(t *testing.T) {
	var seen []vjext.ShortcodeRequest
	add := func(req vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) {
		seen = append(seen, req)
		return vjext.Markdown(req.Output + "\n<!-- seen -->"), nil
	}
	pipeline := fakePipeline{"php": add, "caption": add, "embed": add, "footnotes": add}
	for _, tt := range []struct {
		name, src string
		output    string // part of what Valjean's own stage made
		want      string
	}{
		{"php", "A.\n\n[php]echo 1;[/php]\n\nB.", "```php\necho 1;\n```", "```php\necho 1;\n```\n<!-- seen -->\n\nB."},
		{"caption", `[caption id="x" align="alignnone" width="300"]<img src="http://example.test/a.png" alt="" /> Cap[/caption]`, "<figcaption>Cap</figcaption>", "</figure>\n<!-- seen -->"},
		{"embed", "[embed]https://www.youtube.com/watch?v=dQw4w9WgXcQ[/embed]", "dQw4w9WgXcQ", "\n<!-- seen -->"},
		{"footnotes", "Text[^1]\n\n[footnotes]\n[^1]: A note.\n[/footnotes]", "note", "<!-- seen -->"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			seen = nil
			got, c, warnings := convertWith(t, pipeline, tt.src)
			if len(seen) != 1 || !strings.Contains(seen[0].Output, tt.output) || !reflect.DeepEqual(seen[0].ChangedBy, []string{"valjean"}) {
				t.Fatalf("requests %+v", seen)
			}
			if strings.Contains(seen[0].Output, "XX") {
				t.Errorf("a token leaked into the request: %q", seen[0].Output)
			}
			if !strings.Contains(got, tt.want) || strings.Contains(got, "XX") || c.ext.used["fake"] != 1 || len(warnings) > 0 {
				t.Errorf("got:\n%s\nused %v, warnings %q", got, c.ext.used, warnings)
			}
		})
	}
}

func TestExtendOwnUnchanged(t *testing.T) {
	quiet := func(vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) { return vjext.Unchanged(), nil }
	for _, src := range []string{
		"A.\n\n[php]echo 1;[/php]\n\nB.",
		`[caption align="alignright" width="300"]<img src="http://example.test/a.png" alt="" /> Cap[/caption] Text.`,
		"[embed]https://www.youtube.com/watch?v=dQw4w9WgXcQ[/embed]",
		"[embed]https://other.test/x[/embed]",
		"Text[^1]\n\n[footnotes]\n[^1]: A note.\n[/footnotes]",
	} {
		got, _, _ := convertWith(t, fakePipeline{"php": quiet, "caption": quiet, "embed": quiet, "footnotes": quiet}, src)
		if want := convert(t, src); got != want {
			t.Errorf("an extension that changes nothing changed the page:\n%s\nwant:\n%s", got, want)
		}
	}
}

func TestExtendErrorIsAWarning(t *testing.T) {
	bad := func(vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) {
		return vjext.ShortcodeResponse{}, errors.New("no luck")
	}
	got, _, warnings := convertWith(t, fakePipeline{"video": bad}, "[video]")
	if !strings.Contains(got, "video") || len(warnings) != 1 || warnings[0] != "[video]: no luck" {
		t.Errorf("got %q, warnings %q", got, warnings)
	}
}

func TestExtendRequest(t *testing.T) {
	var seen vjext.ShortcodeRequest
	src := `[video Src="a.mp4" w='3' h=4 wide "two words"]in [b]side[/b][/video]`
	convertWith(t, fakePipeline{"video": func(req vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) {
		seen = req
		return vjext.Markdown("x"), nil
	}}, "<p>"+src+"</p>")
	want := vjext.ShortcodeRequest{
		Name: "video", Attributes: map[string]string{"src": "a.mp4", "w": "3", "h": "4"}, Values: []string{"wide", "two words"},
		Content: "in [b]side[/b]", Source: src, Format: vjext.MarkdownFormat, ChangedBy: []string{}, Post: vjext.Post{ID: 7, Type: "post"},
	}
	if !maps.Equal(seen.Attributes, want.Attributes) || !reflect.DeepEqual(seen, want) {
		t.Errorf("request %+v\nwant    %+v", seen, want)
	}
}

func TestExtendMedia(t *testing.T) {
	const src, own = `A. [audio mp3="http://other.test/x.mp3"] B.`, `<source type="audio/mpeg" src="http://other.test/x.mp3"></audio>`
	for _, tt := range []struct {
		name string
		p    fakePipeline
		want string
	}{
		{"changed", fakePipeline{"audio": func(req vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) {
			return vjext.Markdown(req.Output + "\n<!-- seen -->"), nil
		}}, own + "\n<!-- seen -->"},
		{"unchanged", fakePipeline{"audio": func(vjext.ShortcodeRequest) (vjext.ShortcodeResponse, error) { return vjext.Unchanged(), nil }}, own + "\n\nB."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &converter{
				rewrite: mustHosts(t, "example.test").rewriteForTest,
				warn:    func(format string, args ...any) { t.Errorf(format, args...) },
				ext:     &extender{ctx: t.Context(), pipeline: tt.p, post: vjext.Post{ID: 7, Type: "post"}, used: map[string]int{}},
				planner: &planner{},
				entry:   &planned{},
			}
			if got := c.convertContent(src); !strings.Contains(got, tt.want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}
