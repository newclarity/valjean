package migrate

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

const (
	contactForm7     = "Contact Form 7"
	contactForm7Type = "wpcf7_contact_form"
	// adminEmailTag is what Contact Form 7 calls the site's own address.
	adminEmailTag = "[_site_admin_email]"
)

var (
	reCF7Tag = regexp.MustCompile(`\[([a-zA-Z][0-9a-zA-Z_-]*\*?)(\s[^\]]*?)?(\s*/)?\]`)
	// reCF7Attrs splits a tag's settings from its quoted values.
	reCF7Attrs    = regexp.MustCompile(`^([-+*=0-9a-zA-Z:.!?#$&@_/|%\s]*?)((?:\s*"[^"]*"|\s*'[^']*')*)$`)
	reCF7Value    = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	reCF7Size     = regexp.MustCompile(`^(?:\d*x)?\d*/(\d+)$`)
	reCF7Hash     = regexp.MustCompile(`^[0-9a-f]{7,}$`)
	reMailTag     = regexp.MustCompile(`\[[^\[\]]*\]`)
	reSiteMailTag = regexp.MustCompile(`^\[_`)
	reCF7Copy     = regexp.MustCompile(`(?im)^\s*b?cc:(.*)$`)
	reISODate     = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	reLeftQuotes  = regexp.MustCompile(`["'“”‘’()]+\s*["'“”‘’()]+`)
)

// findCF7Form finds the form that a shortcode names, as the plugin does.
func findCF7Form(site *wpsrc.Site, sc shortcode) (post *wpsrc.Post) {
	var a map[string]string
	var values []string
	var id, title string
	var found *wpsrc.Post

	a, values = parseAttributes(sc.attrs)
	id, title = strings.TrimSpace(a["id"]), strings.TrimSpace(a["title"])
	if sc.name == "contact-form" && len(values) > 0 {
		// The plugin's first shortcode, from before 2011.
		id = values[0]
		if len(values) > 1 {
			title = values[1]
		}
		for _, p := range site.SortedPosts() {
			if p.Type == contactForm7Type && p.MetaValue("_old_cf7_unit_id") == id {
				post = p
				goto end
			}
		}
	}
	for _, p := range site.SortedPosts() {
		if p.Type != contactForm7Type || p.Status == "trash" {
			continue
		}
		if reCF7Hash.MatchString(id) && strings.HasPrefix(p.MetaValue("_hash"), id) {
			post = p
			goto end
		}
		if title != "" && found == nil && strings.EqualFold(decodeEntities(p.Title), decodeEntities(title)) {
			found = p
		}
	}
	post = site.Posts[atoi(id)]
	if post == nil || post.Type != contactForm7Type {
		post = found
	}
end:
	return post
}

// readCF7Form reads a Contact Form 7 form, or returns nil when the sources
// don't hold its fields.
func readCF7Form(site *wpsrc.Site, post *wpsrc.Post) (f *Form) {
	var text string
	var src formSource
	var unsupported []string

	if post == nil {
		goto end
	}
	text = firstText(post.MetaValue("_form"), post.MetaValue("form"))
	if strings.TrimSpace(text) == "" {
		goto end
	}
	f = &Form{Title: pageTitle(post), Plugin: contactForm7}
	src, unsupported = readCF7Tags(strings.ReplaceAll(text, "\r\n", "\n"))
	f.unsupported = unsupported
	f.parts, unsupported = readFormParts(src)
	f.unsupported = append(f.unsupported, unsupported...)
	f.readCF7Mail(site, post)
end:
	return f
}

func cf7Setting(post *wpsrc.Post, key string) (set wpsrc.PHPArray) {
	var v any

	v, _ = wpsrc.ParsePHP(firstText(post.MetaValue("_"+key), post.MetaValue(key)))
	set, _ = v.(wpsrc.PHPArray)
	return set
}

// readCF7Mail reads where the form's messages went and what it said then.
func (f *Form) readCF7Mail(site *wpsrc.Site, post *wpsrc.Post) {
	var mail, reply wpsrc.PHPArray
	var to, subject string

	mail = cf7Setting(post, "mail")
	to = strings.ReplaceAll(mail.Text("recipient"), adminEmailTag, site.Options[wpsrc.AdminEmailOption])
	for _, tag := range reMailTag.FindAllString(to, -1) {
		if !reSiteMailTag.MatchString(tag) {
			f.unsupported = append(f.unsupported, "an address that depends on an answer")
			break
		}
	}
	f.To = reAddress.FindAllString(to, -1)
	for _, m := range reCF7Copy.FindAllStringSubmatch(mail.Text("additional_headers"), -1) {
		f.To = append(f.To, reAddress.FindAllString(m[1], -1)...)
	}
	f.noteCopies()
	subject = strings.ReplaceAll(mail.Text("subject"), "[_site_title]", decodeEntities(site.Options[wpsrc.BlogNameOption]))
	subject = reLeftQuotes.ReplaceAllString(reMailTag.ReplaceAllString(subject, ""), "")
	f.subject = strings.Trim(cleanSpaces(subject), ` "'-:|,“”`)
	f.thanks = oneLine(cf7Setting(post, "messages").Text("mail_sent_ok"))
	reply = cf7Setting(post, "mail_2")
	if truthy(reply, "active") {
		f.note("the visitor no longer gets the automatic reply, or anyone else the second e-mail that WordPress sent")
	}
}

// noteCopies says that one address gets what several did.
func (f *Form) noteCopies() {
	if len(f.To) > 1 {
		f.note("the messages went to %d addresses, and now go to the one you get the key for", len(f.To))
	}
}

// readCF7Tags swaps each tag in a form's template for a stand-in. Its text is
// HTML in which a line break shows.
func readCF7Tags(text string) (src formSource, unsupported []string) {
	var b strings.Builder
	var pos, end, i int
	var name, attrs, content, closing, out string

	src.lines = true
	for _, m := range reCF7Tag.FindAllStringSubmatchIndex(text, -1) {
		if m[0] < pos {
			continue
		}
		if m[0] > 0 && text[m[0]-1] == '[' && m[1] < len(text) && text[m[1]] == ']' {
			// [[name]] shows as [name].
			b.WriteString(text[pos:m[0]-1] + text[m[0]:m[1]])
			pos = m[1] + 1
			continue
		}
		name, attrs, content, end = text[m[2]:m[3]], "", "", m[1]
		if m[4] >= 0 {
			attrs = text[m[4]:m[5]]
		}
		closing = "[/" + name + "]"
		i = strings.Index(text[end:], closing)
		if i >= 0 && !strings.Contains(text[end:end+i], "[") {
			content = text[end : end+i]
			end += i + len(closing)
		}
		b.WriteString(text[pos:m[0]])
		pos = end
		out, name = src.addCF7Tag(cf7Tag{name: name, content: content, closed: i >= 0, attrs: attrs})
		if name != "" {
			unsupported = append(unsupported, name)
		}
		if out == "" && name == "" && !cf7Silent[strings.ToLower(text[m[2]:m[3]])] {
			out = esc(text[m[0]:end])
		}
		b.WriteString(out)
	}
	b.WriteString(text[pos:])
	src.html = b.String()
	return src, unsupported
}

// cf7Silent are the tags that showed something only after a form was sent, or
// as it was being filled in.
var cf7Silent = map[string]bool{"response": true, "count": true, "output": true, "reflection": true}

// cf7Tag is one tag of a form's template.
type cf7Tag struct {
	name, attrs, content string
	closed               bool
	options, values      []string
}

func (t *cf7Tag) has(option string) (ok bool) {
	for _, o := range t.options {
		ok = ok || o == option
	}
	return ok
}

// option is the value of an option written name:value.
func (t *cf7Tag) option(name string) (value string) {
	for _, o := range t.options {
		if strings.HasPrefix(o, name+":") {
			value = o[len(name)+1:]
			break
		}
	}
	return value
}

func (t *cf7Tag) parse() {
	var m []string
	var text string

	text = strings.TrimSpace(reOddSpace.ReplaceAllString(t.attrs, " "))
	m = reCF7Attrs.FindStringSubmatch(text)
	if m == nil {
		t.options = strings.Fields(text)
		return
	}
	t.options = strings.Fields(m[1])
	for _, v := range reCF7Value.FindAllString(m[2], -1) {
		// What follows a | is sent instead, and may be a private address.
		v, _, _ = strings.Cut(v[1:len(v)-1], "|")
		t.values = append(t.values, decodeEntities(strings.TrimSpace(v)))
	}
}

// cf7Types are the tags that become an <input> of a type.
var cf7Types = map[string]string{
	"text": "text", "email": "email", "url": "url", "tel": "tel", "number": "number", "range": "range", "date": "date",
	"textarea": textareaField, "select": selectField, "checkbox": checkboxField, "radio": radioField, "hidden": hiddenField,
}

// add adds a field and returns its stand-in.
func (src *formSource) add(f *formField) string {
	src.fields = append(src.fields, f)
	return fieldMark(len(src.fields) - 1)
}

// addCF7Tag returns the stand-in for a tag, or what keeps the form from
// converting. Both are empty for text that only looks like a tag.
func (src *formSource) addCF7Tag(t cf7Tag) (out, unsupported string) {
	var f *formField
	var typ string
	var required bool

	t.parse()
	typ, required = strings.CutSuffix(strings.ToLower(t.name), "*")
	f = &formField{kind: cf7Types[typ], required: required, id: t.option("id")}
	if len(t.options) > 0 {
		f.name = t.options[0]
	}
	switch {
	case typ == "submit":
		f.kind, f.value = buttonField, "Send"
		if len(t.values) > 0 && t.values[0] != "" {
			f.value = t.values[0]
		}
	case typ == "acceptance":
		f.kind = checkboxField
		if t.has("invert") {
			unsupported = "a box that must stay empty"
			goto end
		}
		f.required = !t.has("optional")
		f.choices = []*formChoice{{value: "Yes", chosen: t.has("default:on"), label: inlineHTML(t.content)}}
		if f.choices[0].label == "" && len(t.values) > 0 {
			f.choices[0].label = esc(t.values[0])
		}
	case typ == "quiz" || typ == "captchac" || typ == "captchar" || reSpamCheck.MatchString(typ):
		f.kind = droppedField
	case typ == "file" || typ == "multifile" || typ == "mfile":
		unsupported = "a file upload"
		goto end
	case typ == "stripe" || typ == "paypal":
		unsupported = "a payment"
		goto end
	case cf7Silent[typ]:
		goto end
	case f.kind == "":
		if len(t.options) > 0 || len(t.values) > 0 || t.closed || strings.ContainsAny(typ, "_-") {
			unsupported = "the tag [" + t.name + "], from another plugin"
		}
		goto end
	case t.option("data") != "":
		unsupported = "a list that WordPress fills in"
		goto end
	case typ == hiddenField:
		if strings.HasPrefix(t.option("default"), "get") || t.option("default") != "" {
			unsupported = "a hidden field that WordPress fills in"
			goto end
		}
		f.value = strings.Join(t.values, " ")
	case typ == "select" || typ == "checkbox" || typ == "radio":
		out = src.addCF7Choices(f, &t)
		goto end
	default:
		f.cf7Settings(&t)
	}
	out = src.add(f)
end:
	return out, unsupported
}

// cf7Settings reads the settings of a field that a visitor types in.
func (f *formField) cf7Settings(t *cf7Tag) {
	var value string
	var m []string

	value = strings.TrimSpace(decodeEntities(t.content))
	if value == "" && len(t.values) > 0 {
		value = t.values[0]
	}
	if t.has("placeholder") || t.has("watermark") {
		f.placeholder = value
	} else {
		f.value = value
	}
	for _, name := range []string{"min", "max", "step", "minlength", "maxlength"} {
		value = t.option(name)
		if f.kind == "date" && (name == "min" || name == "max") && !reISODate.MatchString(value) {
			// "today" and the like needs WordPress to work it out.
			value = ""
		}
		f.limit(name, value)
	}
	for _, o := range t.options {
		m = reCF7Size.FindStringSubmatch(o)
		if m != nil && t.option("maxlength") == "" {
			f.limit("maxlength", m[1])
		}
	}
	f.limit("autocomplete", t.option("autocomplete"))
	if t.has("readonly") {
		f.limit("readonly", "readonly")
	}
}

// addCF7Choices adds a dropdown, boxes or radio buttons.
func (src *formSource) addCF7Choices(f *formField, t *cf7Tag) (out string) {
	var first int
	var other *formField

	if f.kind == radioField || t.has("exclusive") {
		f.required = f.required || f.kind == radioField
		f.kind = radioField
	}
	if f.kind == selectField && (t.has("include_blank") || len(t.values) == 0) {
		f.choices = append(f.choices, &formChoice{label: "—Please choose an option—"})
		first = 1
	}
	for i, v := range t.values {
		f.choices = append(f.choices, &formChoice{label: esc(v), value: v})
		if i == 0 && first == 0 && f.kind == selectField && t.has("first_as_label") {
			f.choices[0].value = ""
		}
	}
	if t.has("multiple") {
		f.limit("multiple", "multiple")
	}
	for _, n := range strings.Split(t.option("default"), "_") {
		at, err := strconv.Atoi(n)
		if err == nil && at > 0 && at <= len(t.values) {
			f.choices[at-1+first].chosen = true
		}
	}
	out = src.add(f)
	if t.has("free_text") && len(t.values) > 0 {
		other = &formField{kind: "text", name: f.name + "-other", label: esc(t.values[len(t.values)-1])}
		out += "<br>" + src.add(other)
	}
	return out
}
