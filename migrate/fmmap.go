package migrate

import (
	"sort"
)

// Theme presets: where each theme looks for a post's featured image.
const (
	PresetPaperMod = "papermod"
	PresetStack    = "stack"
	PresetAnanke   = "ananke"
	PresetBlowfish = "blowfish"
)

// Presets are the theme presets front_matter.preset accepts.
var Presets = []string{PresetPaperMod, PresetStack, PresetAnanke, PresetBlowfish}

// presetImage puts the featured image where a theme looks for it. images:
// stays, for Hugo's own social-card templates.
func presetImage(fm *frontMatter, preset string) {
	var images []string
	var ok bool

	images, ok = fm.Get("images").([]string)
	if !ok || len(images) == 0 {
		return
	}
	switch preset {
	case PresetPaperMod:
		fm.Set("cover", map[string]any{"image": images[0]})
	case PresetStack:
		fm.Set("image", images[0])
	case PresetAnanke:
		fm.Set("featured_image", images[0])
	case PresetBlowfish:
		fm.Set("featureimage", images[0])
	}
}

// mapFrontMatter applies config's front_matter settings to a page: the
// theme preset, then renames, then drops.
func (plan *Plan) mapFrontMatter(page *Page) {
	var s Settings
	var from []string
	var v any

	s = plan.Settings
	presetImage(page.frontMatter, s.FrontMatterPreset)
	for f := range s.FrontMatterRename {
		from = append(from, f)
	}
	sort.Strings(from)
	for _, f := range from {
		v = page.frontMatter.Get(f)
		if v == nil {
			continue
		}
		page.frontMatter.Rename(f, s.FrontMatterRename[f])
	}
	for _, f := range s.FrontMatterDrop {
		page.frontMatter.Delete(f)
	}
}

// postAuthor is the author: value for a post, or "" when the site has one
// author and the site file names none.
func (p *planner) postAuthor(e *planned) (name string) {
	var nicename string
	var ok bool

	if e.post.Author == 0 {
		goto end
	}
	nicename = e.site.Source.Site.Authors[e.post.Author]
	name, ok = e.site.Spec.Authors[nicename]
	if ok {
		goto end
	}
	if len(e.site.Spec.Authors) == 0 && p.authorCount(e.site) < 2 {
		goto end
	}
	name = e.site.Source.Site.AuthorNames[e.post.Author]
	if name == "" {
		name = nicename
	}
end:
	return name
}

// authorCount is how many people wrote the site's converted posts.
func (p *planner) authorCount(sp *SitePlan) (n int) {
	var seen map[int]bool
	var ok bool

	n, ok = p.authors[sp]
	if ok {
		goto end
	}
	seen = map[int]bool{}
	for _, e := range p.entries {
		if e.site == sp && e.post.Author != 0 {
			seen[e.post.Author] = true
		}
	}
	n = len(seen)
	p.authors[sp] = n
end:
	return n
}
