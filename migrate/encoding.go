package migrate

import (
	"regexp"
	"sort"
	"strings"
)

// cp1252High are the characters Windows-1252 shows for bytes 0x80-0xBF:
// what a UTF-8 continuation byte looks like once text is wrongly decoded.
// A no-break space (0xA0) is left out: after å or É it is ordinary text.
const cp1252High = `\x{80}-\x{9F}\x{A1}-\x{BF}€‚ƒ„…†‡ˆ‰Š‹ŒŽ‘’“”•–—˜™š›œžŸ`

// reMojibake is UTF-8 text decoded as Windows-1252 or Latin-1, as happens
// when a latin1 table holds UTF-8: ’ shows as â€™, é as Ã©, and a no-break
// space as Â followed by one.
var reMojibake = regexp.MustCompile(`Â\x{A0}|[Â-ß][` + cp1252High + `]|[à-ï][` + cp1252High + `]{2}`)

// mojibakeSample returns the first mojibake in s, or "".
func mojibakeSample(s string) string {
	return reMojibake.FindString(s)
}

// checkEncoding notes a post whose title, excerpt or content looks
// double-decoded. Nothing is changed.
func (p *planner) checkEncoding(e *planned) {
	var sample string

	for _, s := range []string{e.post.Title, e.post.Excerpt, e.post.Content} {
		sample = mojibakeSample(s)
		if sample != "" {
			break
		}
	}
	if sample == "" {
		return
	}
	p.mojibake[e.site.Spec.Key] = append(p.mojibake[e.site.Spec.Key], mojibakePost{path: e.wpPath, sample: sample})
}

// mojibakePost is one post with garbled characters.
type mojibakePost struct {
	path   string
	sample string
}

// reportEncoding adds one warning per site with garbled text, naming a few
// posts.
func (p *planner) reportEncoding() {
	var sites, examples []string
	var posts []mojibakePost

	for site := range p.mojibake {
		sites = append(sites, site)
	}
	sort.Strings(sites)
	for _, site := range sites {
		posts = p.mojibake[site]
		examples = examples[:0]
		for i := 0; i < len(posts) && i < 3; i++ {
			examples = append(examples, posts[i].path+" ("+posts[i].sample+")")
		}
		p.problem(site, "", "%d posts have text that looks double-encoded, such as %s. This usually means UTF-8 text stored in latin1 tables; exporting again with mysqldump --default-character-set=latin1 usually gives clean UTF-8",
			len(posts), strings.Join(examples, ", "))
	}
}
