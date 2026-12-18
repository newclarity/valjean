package migrate

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	// rePHPSerialized is a value PHP's serialize() wrote: a:2:{...},
	// s:5:"hello";, O:8:"stdClass":..., i:3;, b:1; and the like.
	rePHPSerialized = regexp.MustCompile(`^(?:[aO]:\d+:|s:\d+:"|[idb]:[-\d.]+;$|N;$)`)
	reInteger       = regexp.MustCompile(`^-?(?:0|[1-9]\d{0,17})$`)
)

// copyMeta copies the site file's meta keys into front matter. A value
// PHP serialized is reported and left out rather than guessed at.
func (p *planner) copyMeta(e *planned, fm *frontMatter) {
	var keys, values []string
	var field string
	var out []any

	for key := range e.site.Spec.Meta {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		field = e.site.Spec.Meta[key]
		if field == "" {
			field = key
		}
		values = e.post.Meta[key]
		out = out[:0]
		for _, v := range values {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			if rePHPSerialized.MatchString(v) {
				p.problem(e.site.Spec.Key, e.wpPath, "meta %s holds a serialized PHP value; left out of front matter", key)
				continue
			}
			out = append(out, metaScalar(v))
		}
		switch len(out) {
		case 0:
		case 1:
			fm.Set(field, out[0])
		default:
			fm.Set(field, append([]any(nil), out...))
		}
	}
}

// metaScalar is a meta value as YAML should see it: a whole number stays a
// number, anything else is a string.
func metaScalar(v string) (out any) {
	var n int64
	var err error

	out = v
	if !reInteger.MatchString(v) {
		goto end
	}
	n, err = strconv.ParseInt(v, 10, 64)
	if err == nil {
		out = n
	}
end:
	return out
}

// metaKey counts one postmeta key across converted posts.
type metaKey struct {
	key     string
	posts   int
	example string
}

// countMeta records which meta keys a converted post has, for the report
// that helps choose keys for the site file's meta:.
func (p *planner) countMeta(e *planned) {
	var mk *metaKey
	var name string

	for key, values := range e.post.Meta {
		name = e.site.Spec.Key + "\t" + key
		mk = p.metaKeys[name]
		if mk == nil {
			mk = &metaKey{key: name}
			p.metaKeys[name] = mk
		}
		mk.posts++
		if mk.example == "" && len(values) > 0 {
			mk.example = values[0]
		}
	}
}

// metaReport renders meta-keys.tsv: every postmeta key on converted posts,
// most used first.
func (plan *Plan) metaReport() []byte {
	var b strings.Builder
	var ex string

	b.WriteString("# Postmeta keys on converted posts. Copy one into front matter with meta: in the site file.\n")
	b.WriteString("site\tkey\tposts\texample\n")
	for _, mk := range plan.MetaKeys {
		ex = strings.Join(strings.Fields(mk.example), " ")
		if len(ex) > 60 {
			ex = ex[:57] + "..."
		}
		if rePHPSerialized.MatchString(ex) {
			ex = "(serialized PHP)"
		}
		fmt.Fprintf(&b, "%s\t%d\t%s\n", mk.key, mk.posts, ex)
	}
	return []byte(b.String())
}

// sortedMetaKeys lists the counted keys, most used first.
func (p *planner) sortedMetaKeys() (keys []*metaKey) {
	for _, mk := range p.metaKeys {
		keys = append(keys, mk)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].posts != keys[j].posts {
			return keys[i].posts > keys[j].posts
		}
		return keys[i].key < keys[j].key
	})
	return keys
}
