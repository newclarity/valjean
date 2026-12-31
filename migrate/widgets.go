package migrate

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

// reWidgetID is a widget as a sidebar lists it, such as recent-posts-2.
var reWidgetID = regexp.MustCompile(`^(.+)-(\d+)$`)

// widgetNames are the names WordPress shows for its widgets that aren't just
// their key in words.
var widgetNames = map[string]string{
	"rss": "RSS", "nav_menu": "Navigation Menu", "custom_html": "Custom HTML",
	"media_image": "Image", "media_gallery": "Gallery", "media_audio": "Audio", "media_video": "Video",
}

// reportSidebars warns of the widgets a classic theme showed around every
// page, since the Hugo theme's own sidebar and footer take their place. Only
// a dump records them.
func (p *planner) reportSidebars(sp *SitePlan) {
	var site *wpsrc.Site
	var v any
	var sidebars, ids wpsrc.PHPArray
	var id string
	var names []string
	var ok bool

	site = sp.Source.Site
	// A block theme shows none, though WordPress keeps the old theme's.
	if loadBlockTheme(site).used() {
		goto end
	}
	v, _ = wpsrc.ParsePHP(site.Options[wpsrc.SidebarsOption])
	sidebars, _ = v.(wpsrc.PHPArray)
	for _, sidebar := range sidebars {
		if sidebar.Key == "wp_inactive_widgets" || strings.HasPrefix(sidebar.Key, "orphaned_widgets") {
			continue
		}
		ids, _ = sidebar.Value.(wpsrc.PHPArray)
		names = nil
		for _, item := range ids {
			id, ok = item.Value.(string)
			if ok {
				names = append(names, widgetName(site, id))
			}
		}
		if len(names) > 0 {
			p.problem(sp.Spec.Key, "", "the widgets in the WordPress theme's %s aren't converted; put what you need in your Hugo theme: %s", sidebar.Key, strings.Join(names, ", "))
		}
	}
end:
	return
}

// widgetName describes a widget by its kind and its title or text.
func widgetName(site *wpsrc.Site, id string) (name string) {
	var m []string
	var v any
	var all, settings wpsrc.PHPArray
	var ok bool
	var text string

	name = id
	m = reWidgetID.FindStringSubmatch(id)
	if m == nil {
		goto end
	}
	v, _ = wpsrc.ParsePHP(site.Options[wpsrc.WidgetOptionPrefix+m[1]])
	all, _ = v.(wpsrc.PHPArray)
	settings = all.Array(m[2])
	if m[1] == "block" {
		name = blockWidgetName(settings.Text("content"))
		goto end
	}
	name, ok = widgetNames[m[1]]
	if !ok {
		name = humanize(m[1])
	}
	for _, key := range []string{"title", "text", "content"} {
		text = plainText(settings.Text(key))
		if text != "" {
			name += fmt.Sprintf(" %q", shorten(text))
			break
		}
	}
end:
	return name
}

// blockWidgetName names the blocks WordPress filled in, or else quotes what a
// block widget says.
func blockWidgetName(content string) (name string) {
	var names []string
	var walk func(blocks []*block)
	var text string

	walk = func(blocks []*block) {
		for _, b := range blocks {
			if b.empty {
				names = append(names, humanize(b.name[strings.LastIndex(b.name, "/")+1:]))
			}
			walk(b.children)
		}
	}
	walk(parseBlocks(content))
	name = strings.Join(names, " and ")
	text = plainText(content)
	switch {
	case name != "":
	case text != "":
		name = fmt.Sprintf("Block %q", shorten(text))
	default:
		name = "Block"
	}
	return name
}

// shorten cuts text to what a warning quotes.
func shorten(text string) string {
	var r []rune

	r = []rune(text)
	if len(r) > excerptLen {
		text = string(r[:excerptLen]) + "…"
	}
	return text
}
