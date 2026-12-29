package migrate

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

var (
	// reBlockTag is one block delimiter: an opening, closing or self-closing
	// comment. WordPress escapes "--" and ">" inside the attributes.
	reBlockTag = regexp.MustCompile(`(?s)<!--\s+(/)?wp:([a-z][a-z0-9_-]*(?:/[a-z][a-z0-9_-]*)?)\s+(\{.*?\}\s+)?(/)?-->`)
	// reFormBlock is a form plugin's block, such as jetpack/contact-form,
	// wpforms/form-selector or gravityforms/form.
	reFormBlock = regexp.MustCompile(`(?:^|[/-])(?:forms?|wpforms|gravityforms|ninja-forms|fluentfom|forminator|formidable)(?:[/-]|$)`)
	// reThemeBlock is a block that shows what a Hugo theme shows by itself:
	// the site's name and menus, and a post's own title, date and comments.
	reThemeBlock = regexp.MustCompile(`^(?:site-(?:logo|title|tagline)|navigation(?:-.+)?|home-link|page-list|loginout|post-.+|comments?(?:-.+)?|avatar|spacer)$`)
)

// block is one Gutenberg block found in post content.
type block struct {
	// name lacks the core/ prefix WordPress leaves out too.
	name  string
	attrs map[string]any
	// start and end bound the whole block in its source; innerStart and
	// innerEnd bound what is between its delimiters.
	start, end, innerStart, innerEnd int
	// empty is set for a self-closing block, whose content WordPress made
	// when it showed the page.
	empty    bool
	children []*block
}

// parseBlocks finds the blocks of src, nested as they are there. A block
// that is never closed, or closed but never opened, is left out.
func parseBlocks(src string) (blocks []*block) {
	var stack []*block
	var b *block
	var name string
	var i int

	add := func(b *block) {
		if len(stack) == 0 {
			blocks = append(blocks, b)
			return
		}
		stack[len(stack)-1].children = append(stack[len(stack)-1].children, b)
	}
	for _, m := range reBlockTag.FindAllStringSubmatchIndex(src, -1) {
		name = strings.TrimPrefix(src[m[4]:m[5]], "core/")
		if m[2] >= 0 {
			for i = len(stack) - 1; i >= 0 && stack[i].name != name; i-- {
			}
			if i < 0 {
				continue
			}
			b = stack[i]
			// Blocks left open inside this one end up beside each other.
			for _, open := range stack[i+1:] {
				b.children = append(b.children, open.children...)
			}
			b.innerEnd, b.end = m[0], m[1]
			stack = stack[:i]
			add(b)
			continue
		}
		b = &block{name: name, start: m[0], end: m[1], innerStart: m[1], innerEnd: m[1], empty: m[8] >= 0}
		if m[6] >= 0 {
			b.attrs = blockAttrs(src[m[6]:m[7]])
		}
		if b.empty {
			add(b)
			continue
		}
		stack = append(stack, b)
	}
	for _, open := range stack {
		blocks = append(blocks, open.children...)
	}
	return blocks
}

// blockAttrs decodes a block's attributes; ones that aren't JSON are ignored.
func blockAttrs(text string) (attrs map[string]any) {
	var err error

	err = json.Unmarshal([]byte(text), &attrs)
	if err != nil {
		attrs = nil
	}
	return attrs
}

// text is a string attribute, or "".
func (b *block) text(key string) (s string) {
	s, _ = b.attrs[key].(string)
	return s
}

// number is a whole-number attribute, or 0.
func (b *block) number(key string) int {
	f, _ := b.attrs[key].(float64)
	return int(f)
}

// inner is what is between a block's delimiters.
func (b *block) inner(src string) string {
	return src[b.innerStart:b.innerEnd]
}

// replaceBlocks returns src with each block that replace accepts swapped for
// the text it gives. Blocks inside a replaced one are not visited.
func replaceBlocks(src string, replace func(b *block) (text string, ok bool)) string {
	var out strings.Builder
	var pos int
	var walk func(blocks []*block)

	walk = func(blocks []*block) {
		for _, b := range blocks {
			text, ok := replace(b)
			if !ok {
				walk(b.children)
				continue
			}
			out.WriteString(src[pos:b.start])
			out.WriteString(text)
			pos = b.end
		}
	}
	walk(parseBlocks(src))
	out.WriteString(src[pos:])
	return out.String()
}

// DroppedBlock is a kind of block one page used whose content WordPress made
// as it showed the page, so the sources hold nothing to convert.
type DroppedBlock struct {
	Name string
	Site string
	Path string // the page's new path
	Uses int
}

// findDroppedBlocks records the blocks a post's content uses that leave
// nothing behind, and warns of each form among them.
func (p *planner) findDroppedBlocks(e *planned, content string) {
	var counts map[string]int
	var names []string
	var walk func(blocks []*block)

	counts = map[string]int{}
	walk = func(blocks []*block) {
		for _, b := range blocks {
			switch {
			case reFormBlock.MatchString(b.name) && !keepsForm(b.inner(content)):
				counts[b.name]++
			case b.name == "query":
				counts[b.name]++
			case !b.empty:
				walk(b.children)
			case !reThemeBlock.MatchString(b.name):
				counts[b.name]++
			}
		}
	}
	walk(parseBlocks(content))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if reFormBlock.MatchString(name) {
			p.problem(e.site.Spec.Key, e.path, "the page had a form (block %s), which was left out; link an e-mail address there or use a form service", name)
			continue
		}
		p.plan.DroppedBlocks = append(p.plan.DroppedBlocks, DroppedBlock{
			Name: name, Site: e.site.Spec.Key, Path: e.path, Uses: counts[name],
		})
	}
}

// keepsForm reports whether a form block saved something that stays in the
// page: the form's HTML, or a shortcode, which is reported by itself.
func keepsForm(inner string) bool {
	return strings.Contains(strings.ToLower(inner), "<form") || reShortcode.MatchString(inner)
}

// DroppedBlockSummary counts, for each dropped block, the pages that used
// it, most used first.
func (plan *Plan) DroppedBlockSummary() (names []string, pages map[string]int) {
	pages = map[string]int{}
	for _, d := range plan.DroppedBlocks {
		if pages[d.Name] == 0 {
			names = append(names, d.Name)
		}
		pages[d.Name]++
	}
	sort.SliceStable(names, func(i, j int) bool {
		if pages[names[i]] != pages[names[j]] {
			return pages[names[i]] > pages[names[j]]
		}
		return names[i] < names[j]
	})
	return names, pages
}
