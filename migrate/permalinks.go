package migrate

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/wpsrc"
)

// PermalinksAction says what valjean does with the Hugo config's permalinks.
type PermalinksAction string

const (
	// PermalinksOff means posts keep url: and there is no block to suggest:
	// the setting is off or the WordPress structure has no Hugo equivalent.
	PermalinksOff PermalinksAction = "off"
	// PermalinksAppend means valjean appends its block to the Hugo config.
	PermalinksAppend PermalinksAction = "append"
	// PermalinksPresent means valjean's block is already in the Hugo config.
	PermalinksPresent PermalinksAction = "present"
	// PermalinksManual means the Hugo config is left alone: posts keep url:
	// and valjean prints the block for the user to add.
	PermalinksManual PermalinksAction = "manual"
)

// permalinksMarker starts the block valjean appends, so a later run knows
// the block is its own.
const permalinksMarker = "# Added by valjean: WordPress permalinks for converted posts."

// hugoConfigNames are the config files Hugo looks for, in Hugo's order.
var hugoConfigNames = []string{
	"hugo.toml", "hugo.yaml", "hugo.yml", "hugo.json",
	"config.toml", "config.yaml", "config.yml", "config.json",
}

// wpToHugo maps the WordPress structure tags Hugo permalinks can express.
var wpToHugo = map[string]string{
	"%year%":     ":year",
	"%monthnum%": ":month",
	"%day%":      ":day",
	"%postname%": ":contentbasename",
}

var (
	reStructureTag = regexp.MustCompile(`%[a-z_]+%`)
	// rePermalinksKey finds any permalinks setting, at any depth, in TOML
	// ([permalinks], [x.permalinks], permalinks = …) or YAML (permalinks:).
	rePermalinksKey = regexp.MustCompile(`(?m)^\s*(?:\[[^\]\n]*\bpermalinks\b|permalinks\s*[=:])`)
	// reHugoSafeName is a bundle name Hugo puts in a URL unchanged.
	reHugoSafeName = regexp.MustCompile(`^[a-z0-9_-]+$`)
)

// HugoPermalinks is the plan for Hugo's permalinks setting. When it is used,
// a post whose WordPress URL the pattern reproduces gets no url: field.
type HugoPermalinks struct {
	Action PermalinksAction
	// Section is the Hugo section the pattern applies to, such as "posts".
	Section string
	// Pattern is the Hugo permalink, such as "/:year/:contentbasename/".
	Pattern string
	// ConfigFile is the Hugo config file, relative to the site, if found.
	ConfigFile string
	// Reason says why the action is off or manual.
	Reason string
	// Matched counts posts whose url: the pattern replaces.
	Matched int
}

// Block is the config text that sets the pattern, in the config's format.
func (h *HugoPermalinks) Block() (block string) {
	if isYAMLConfig(h.ConfigFile) {
		block = fmt.Sprintf("%s\npermalinks:\n  %s: %q\n", permalinksMarker, h.Section, h.Pattern)
		goto end
	}
	block = fmt.Sprintf("%s\n[permalinks]\n  %s = %q\n", permalinksMarker, h.Section, h.Pattern)
end:
	return block
}

// Used reports whether posts rely on the pattern instead of url:.
func (h *HugoPermalinks) Used() bool {
	return h.Action == PermalinksAppend || h.Action == PermalinksPresent
}

func isYAMLConfig(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

// planPermalinks decides how posts get their URLs.
func (p *planner) planPermalinks() (h *HugoPermalinks, err error) {
	var structure string
	var exists bool
	var data []byte
	var fp dt.Filepath

	h = &HugoPermalinks{Action: PermalinksOff}
	if !p.plan.Settings.HugoPermalinks {
		h.Reason = "outputs.hugo_permalinks is off"
		goto end
	}
	h.Section, h.Reason = postsSection(p.plan.Settings)
	if h.Reason != "" {
		goto end
	}
	structure = p.mainStructure()
	h.Pattern, h.Reason = hugoPattern(structure)
	if h.Reason != "" {
		goto end
	}
	h.Action = PermalinksManual
	exists, err = dt.DirPathJoin(p.plan.SiteDir, "config").Exists()
	if err != nil {
		goto end
	}
	if exists {
		h.Reason = "the site keeps its Hugo config in a config/ folder"
		goto end
	}
	for _, name := range hugoConfigNames {
		fp = p.plan.file(name)
		exists, err = fp.Exists()
		if err != nil {
			goto end
		}
		if exists {
			h.ConfigFile = name
			break
		}
	}
	if h.ConfigFile == "" {
		h.Reason = "no Hugo config file found"
		goto end
	}
	if strings.HasSuffix(h.ConfigFile, ".json") {
		h.Reason = h.ConfigFile + " is JSON, which valjean does not edit"
		goto end
	}
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingHugoConfig, fp.ErrKV(), err)
		goto end
	}
	h.Action, h.Reason = permalinksState(string(data), h)
end:
	return h, err
}

// permalinksState decides from the config's text whether valjean may add its
// block, finds its block already there, or must leave the config alone.
func permalinksState(text string, h *HugoPermalinks) (action PermalinksAction, reason string) {
	switch {
	case strings.Contains(text, h.Block()):
		action = PermalinksPresent
	case strings.Contains(text, permalinksMarker):
		action = PermalinksManual
		reason = h.ConfigFile + " has a permalinks block from an earlier run that no longer matches; replace it with the one below"
	case rePermalinksKey.MatchString(text):
		action = PermalinksManual
		reason = h.ConfigFile + " already sets permalinks"
	default:
		action = PermalinksAppend
	}
	return action, reason
}

// postsSection is the Hugo section posts are in, or why there is none.
func postsSection(s Settings) (section, reason string) {
	var content string

	content = strings.Trim(s.ContentDir, "/") + "/"
	section = strings.TrimPrefix(strings.Trim(s.PostsDir, "/"), content)
	if section == strings.Trim(s.PostsDir, "/") || section == "" || strings.Contains(section, "/") {
		reason = fmt.Sprintf("the posts folder %s is not a top-level section of %s", s.PostsDir, s.ContentDir)
		section = ""
	}
	return section, reason
}

// mainStructure is the permalink structure of the site with the most posts.
func (p *planner) mainStructure() (structure string) {
	var best, n int

	best = -1
	for _, sp := range p.plan.Sites {
		n = 0
		for _, post := range sp.Source.Site.Posts {
			if post.Type == wpsrc.PostType {
				n++
			}
		}
		if n > best {
			best = n
			structure = postStructure(sp.Source.Site)
		}
	}
	return structure
}

// postStructure is the structure permalink() uses for a site's posts.
func postStructure(site *wpsrc.Site) (structure string) {
	structure = site.Options[wpsrc.PermalinkOption]
	if structure == "" || strings.Contains(structure, "?") {
		structure = fallbackPermalink
	}
	return structure
}

// hugoPattern translates a WordPress permalink structure into a Hugo
// permalink, or says why it cannot.
func hugoPattern(structure string) (pattern, reason string) {
	var bad []string

	if !strings.Contains(structure, "%postname%") {
		reason = fmt.Sprintf("the permalink structure %s has no %%postname%%", structure)
		goto end
	}
	pattern = reStructureTag.ReplaceAllStringFunc(structure, func(tag string) string {
		hugo, ok := wpToHugo[tag]
		if !ok {
			bad = append(bad, tag)
		}
		return hugo
	})
	if len(bad) > 0 {
		reason = fmt.Sprintf("Hugo permalinks cannot express %s in the permalink structure %s", strings.Join(bad, ", "), structure)
		pattern = ""
		goto end
	}
	pattern = "/" + strings.Trim(reSlashes.ReplaceAllString(pattern, "/"), "/") + "/"
end:
	return pattern, reason
}

// usesPermalink reports whether Hugo's pattern gives a post exactly the URL
// it had in WordPress, so the post needs no url: field.
func (p *planner) usesPermalink(e *planned, bundle string) (ok bool) {
	var h *HugoPermalinks
	var t time.Time
	var name, want string
	var err error

	h = p.plan.Permalinks
	if h == nil || !h.Used() || e.post.Type != wpsrc.PostType {
		goto end
	}
	name = path.Base(bundle)
	if !reHugoSafeName.MatchString(name) {
		goto end
	}
	t, err = time.Parse(wpDateLayout, e.post.Date)
	if err != nil {
		goto end
	}
	want = strings.NewReplacer(
		":year", t.Format("2006"),
		":month", t.Format("01"),
		":day", t.Format("02"),
		":contentbasename", name,
	).Replace(h.Pattern)
	ok = want == e.path
end:
	return ok
}

// writePermalinks appends valjean's block to the Hugo config when planned.
func (plan *Plan) writePermalinks(result *WriteResult) (err error) {
	var fp dt.Filepath
	var data []byte
	var h *HugoPermalinks

	h = plan.Permalinks
	if h == nil || h.Action != PermalinksAppend {
		goto end
	}
	fp = plan.file(h.ConfigFile)
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingHugoConfig, fp.ErrKV(), err)
		goto end
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	data = append(data, "\n"+h.Block()...)
	err = fp.WriteFile(data, 0o644)
	if err != nil {
		err = NewErr(ErrWritingHugoConfig, fp.ErrKV(), err)
		goto end
	}
	result.Files = append(result.Files, h.ConfigFile)
	result.PermalinksAdded = true
end:
	return err
}
