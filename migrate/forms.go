package migrate

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

// formsMarker starts the block valjean appends to the Hugo config, so a later
// run knows the block is its own.
const formsMarker = "# Added by valjean: the Web3Forms keys of your contact forms."

// FormService is where a user gets a key for their forms.
const FormService = "https://web3forms.com"

var (
	reFormsKey     = regexp.MustCompile(`(?m)^\s*(?:\[\s*params\s*\.\s*valjean\b|valjean\s*[=:]|params\s*\.\s*valjean\b)`)
	reInlineParams = regexp.MustCompile(`(?m)^params\s*=`)
	reYAMLParams   = regexp.MustCompile(`(?m)^["']?params["']?\s*:`)
	// rePlainTitle is a form title that says nothing, such as "Contact form 1".
	rePlainTitle  = regexp.MustCompile(`(?i)^(?:(?:contact |blank |simple |new )*form(?:\s*#?\d+)?|untitled.*|\(untitled\)|\(no title\))?$`)
	reParentheses = regexp.MustCompile(`\([^()]*\)`)
	reAddress     = regexp.MustCompile(`[^\s<>,;"']+@[^\s<>,;"']+`)
)

// reservedNames are the field names that mean something to Web3Forms.
var reservedNames = []string{
	"access_key", "access-key", "apikey", "redirect", "botcheck", "from_name", "from-name", "replyto", "ccemail", "webhook",
	"attachment", "recaptcha_response", "recaptcha-response", "h-captcha-response",
}

// maxFieldName is how much of a label becomes a field's name.
const maxFieldName = 40

// Form is one form of the WordPress site.
type Form struct {
	// Name is what the site file, the pages and the Hugo config call it.
	Name  string
	Title string
	// Plugin made it.
	Plugin string
	Site   string
	// To are the addresses WordPress sent the messages to, when known.
	To []string
	// Pages are the new paths of the pages that show it.
	Pages []string
	// LeftOut says why the form isn't on those pages any more, or is empty.
	LeftOut string
	// Dropped is set when the site file leaves the form out.
	Dropped bool
	// HasKey is set when the site file has a key for it.
	HasKey bool
	// Notes say what works differently from before.
	Notes []string

	subject string
	// pageSubject is set for a form whose subject names its page.
	pageSubject bool
	thanks      string
	redirect    string
	parts       []formPart
	unsupported []string
}

// HugoForms is the plan for the forms' part of the Hugo config.
type HugoForms struct {
	// Action is what happens to the Hugo config, as for its permalinks.
	Action PermalinksAction
	// Key is for every form that isn't in Keys, which holds keys by form name.
	Key  string
	Keys map[string]string
	// ConfigFile is the Hugo config file, relative to the site, if found.
	ConfigFile string
	// Reason says why the action is manual.
	Reason string
}

// Block is the config text that sets the keys, in the config's format.
func (h *HugoForms) Block() string {
	var b strings.Builder
	var names []string

	for name := range h.Keys {
		names = append(names, name)
	}
	sort.Strings(names)
	b.WriteString(formsMarker + "\n")
	if isYAMLConfig(h.ConfigFile) {
		b.WriteString("params:\n  valjean:\n    forms:\n      key: " + quoted(h.Key) + "\n")
		if len(names) > 0 {
			b.WriteString("      keys:\n")
		}
		for _, name := range names {
			b.WriteString("        " + name + ": " + quoted(h.Keys[name]) + "\n")
		}
		goto end
	}
	b.WriteString("[params.valjean.forms]\n  key = " + quoted(h.Key) + "\n")
	if len(names) > 0 {
		b.WriteString("  [params.valjean.forms.keys]\n")
	}
	for _, name := range names {
		b.WriteString("    " + name + " = " + quoted(h.Keys[name]) + "\n")
	}
end:
	return b.String()
}

// placeForm gives the text that shows a form on the converter's page, or ""
// for a form that is left out. id tells the site's forms apart, and read reads
// the form the first time a page shows it. The caller calls keep once the text
// is in the page.
func (c *converter) placeForm(id string, read func() *Form) (text string, keep func()) {
	var p *planner
	var f *Form
	var spec *sitespec.Spec
	var key string

	p = c.planner
	spec = c.entry.site.Spec
	key = spec.Key + " " + id
	f = p.forms[key]
	if f == nil {
		f = read()
		f.Site = spec.Key
		f.finish()
		f.Name = freeName(f.slug(c.entry), p.formNames)
		f.Dropped = spec.Forms.Each[f.Name].Dropped()
		f.HasKey = spec.Forms.KeyFor(f.Name) != ""
		p.forms[key] = f
	}
	if f.LeftOut == "" && !f.Dropped {
		text = c.formShortcode(f)
	}
	keep = func() {
		if len(f.Pages) == 0 {
			p.plan.Forms = append(p.plan.Forms, f)
		}
		if !slices.Contains(f.Pages, c.entry.path) {
			f.Pages = append(f.Pages, c.entry.path)
		}
		if text != "" {
			p.plan.ListShortcodes["form"] = true
		}
	}
	return text, keep
}

// slug is a form's name before it is made unique: its title or, if that says
// nothing, the page's.
func (f *Form) slug(e *planned) (name string) {
	if !rePlainTitle.MatchString(strings.TrimSpace(f.Title)) {
		name = slugOf(f.Title)
	}
	if name == "" {
		name = slugOf(e.post.Name)
	}
	if name == "" && e.post.ID != 0 {
		name = slugOf(pageTitle(e.post))
	}
	return firstText(name, "contact")
}

func slugOf(text string) string {
	return strings.Trim(reTitleChars.ReplaceAllString(strings.ToLower(decodeEntities(text)), "-"), "-")
}

// finish names the fields and decides whether all of the form converts.
func (f *Form) finish() {
	var answers int

	for _, part := range f.parts {
		if part.field != nil && part.field.kind != hiddenField && part.field.kind != buttonField {
			answers++
		}
	}
	if f.LeftOut != "" {
		return
	}
	if len(f.unsupported) > 0 {
		f.LeftOut = "it has " + strings.Join(f.unsupported, ", ")
		return
	}
	if answers == 0 {
		f.LeftOut = "it has no fields that Valjean can read"
		return
	}
	f.nameFields()
}

// nameFields gives each field the name its answer has in the e-mail. Web3Forms
// replies to the field called email and takes the subject from subject.
func (f *Form) nameFields() {
	var taken map[string]bool
	var texts, emails int
	var name string

	taken = map[string]bool{}
	for _, name = range reservedNames {
		taken[name] = true
	}
	for _, part := range f.parts {
		if part.field == nil {
			continue
		}
		switch part.field.kind {
		case textareaField:
			texts++
		case "email":
			emails++
		}
	}
	for _, part := range f.parts {
		if part.field == nil || part.field.kind == buttonField {
			continue
		}
		name = part.field.plainName()
		switch {
		case part.field.kind == "email" && emails > 0:
			name, emails = "email", 0
		case part.field.kind != "email" && name == "email" && emails > 0:
			name = "email-2"
		case part.field.kind == textareaField && texts == 1:
			name = "message"
		}
		part.field.name = freeName(name, taken)
		if part.field.kind == checkboxField && len(part.field.choices) > 1 && part.field.required {
			f.note("nothing makes a visitor tick one of the boxes of %q, since HTML can't", part.field.title())
		}
	}
}

func (f *Form) note(format string, args ...any) {
	f.Notes = append(f.Notes, fmt.Sprintf(format, args...))
}

// title is the text that names a field.
func (f *formField) title() string {
	return cleanSpaces(decodeEntities(stripTags(firstText(f.label, esc(f.placeholder), esc(f.aria), esc(humanize(f.name))))))
}

// plainName is a field's own name if it is made of words, or else its label.
func (f *formField) plainName() (name string) {
	name = strings.ReplaceAll(strings.ToLower(f.name), "_", "-")
	name = strings.TrimPrefix(name, "your-")
	if !rePlainName.MatchString(name) {
		name = slugOf(reParentheses.ReplaceAllString(decodeEntities(stripTags(firstText(f.label, esc(f.placeholder), esc(f.aria)))), ""))
		name = strings.TrimPrefix(name, "your-")
		if len(name) > maxFieldName {
			name = name[:maxFieldName]
			name = name[:max(strings.LastIndex(name, "-"), 1)]
		}
	}
	if name == "" {
		name = f.kind
	}
	if name == "full-name" || name == "fullname" {
		name = "name"
	}
	return name
}

// formShortcode is the form as the page's Markdown holds it: its fields, in a
// Hugo shortcode that adds the rest.
func (c *converter) formShortcode(f *Form) string {
	var b strings.Builder
	var extra, subject string
	var hasButton, hasSubject bool

	extra = c.formEnd(f)
	b.WriteString("{{< valjean/form " + hugoArg(f.Name) + extra + " >}}\n")
	for _, part := range f.parts {
		if part.field == nil {
			b.WriteString("<" + part.tag + ">" + part.text + "</" + part.tag + ">\n")
			continue
		}
		hasButton = hasButton || part.field.kind == buttonField
		hasSubject = hasSubject || part.field.name == "subject"
		b.WriteString(part.field.html())
	}
	subject = f.subject
	if f.pageSubject {
		subject = strings.TrimSpace(subject + " " + pageTitle(c.entry.post))
	}
	if subject != "" && !hasSubject {
		b.WriteString(`<input type="hidden" name="subject" value="` + esc(subject) + `">` + "\n")
	}
	if !hasButton {
		b.WriteString("<button>Send</button>\n")
	}
	b.WriteString("{{< /valjean/form >}}")
	// Hugo would take two braces in the form's own text for a shortcode.
	return c.rewriteLinks(escapeBraces(b.String()))
}

// escapeBraces keeps the braces of the form's shortcode and no others.
func escapeBraces(s string) string {
	var lines []string

	lines = strings.Split(s, "\n")
	for i := 1; i < len(lines)-1; i++ {
		lines[i] = strings.ReplaceAll(lines[i], "{{", "&#123;&#123;")
	}
	return strings.Join(lines, "\n")
}

// formEnd is the shortcode's argument for what a visitor sees after sending:
// the old form's thanks, or the page it went to.
func (c *converter) formEnd(f *Form) (arg string) {
	var to string

	if f.redirect != "" {
		to = c.rewrite(f.redirect)
	}
	switch {
	case strings.HasPrefix(to, "/") && !strings.HasPrefix(to, "//"):
		arg = " " + hugoArg(to)
	case to != "":
		f.noteOnce("a visitor stays on the site after sending, instead of going to " + to)
	}
	if arg == "" && f.thanks != "" {
		arg = " " + hugoArg(f.thanks)
	}
	return arg
}

func (f *Form) noteOnce(text string) {
	if !slices.Contains(f.Notes, text) {
		f.Notes = append(f.Notes, text)
	}
}

// hugoArg is a shortcode's argument.
func hugoArg(s string) string {
	s = strings.NewReplacer("`", "'", "}}", "} }", "{{", "{ {").Replace(cleanSpaces(s))
	if strings.ContainsAny(s, `"\`) {
		return "`" + s + "`"
	}
	return `"` + s + `"`
}

// html is a field, one line for each element a user may want to edit.
func (f *formField) html() (out string) {
	var label, help, attrs string

	label = cleanSpaces(f.label)
	help = cleanSpaces(f.help)
	if help != "" {
		help = " <small>" + help + "</small>"
	}
	attrs = ` name="` + esc(f.name) + `"`
	for _, limit := range f.limits {
		if limit[1] == limit[0] {
			attrs += " " + limit[0]
			continue
		}
		attrs += " " + limit[0] + `="` + escLine(limit[1]) + `"`
	}
	if f.placeholder != "" {
		attrs += ` placeholder="` + escLine(f.placeholder) + `"`
	}
	if label == "" && !f.hasChoices() && f.kind != hiddenField && f.kind != buttonField {
		if f.placeholder == "" {
			label = esc(f.title())
		} else {
			attrs += ` aria-label="` + escLine(firstText(f.aria, f.placeholder)) + `"`
		}
	}
	if f.required && f.kind != hiddenField {
		attrs += " required"
	}
	if label != "" {
		label += " "
	}
	switch f.kind {
	case buttonField:
		out = "<button>" + esc(firstText(cleanSpaces(f.value), "Send")) + "</button>\n"
	case hiddenField:
		out = `<input type="hidden"` + attrs + ` value="` + escLine(f.value) + `">` + "\n"
	case textareaField:
		out = "<label>" + label + "<textarea" + attrs + ">" + escLine(f.value) + "</textarea>" + help + "</label>\n"
	case selectField:
		out = "<label>" + label + "<select" + attrs + ">\n"
		for _, choice := range f.choices {
			out += `<option` + choice.attrs(" selected") + ">" + cleanSpaces(choice.label) + "</option>\n"
		}
		out += "</select>" + help + "</label>\n"
	case checkboxField, radioField:
		out = f.choicesHTML(help)
	default:
		if f.kind != "text" {
			attrs = ` type="` + f.kind + `"` + attrs
		}
		if f.value != "" {
			attrs += ` value="` + escLine(f.value) + `"`
		}
		out = "<label>" + label + "<input" + attrs + ">" + help + "</label>\n"
	}
	return out
}

// escLine escapes text for an attribute, on one line.
func escLine(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(esc(s), "\r", ""), "\n", "&#10;")
}

// attrs are a choice's value, unless it is the same as its label, and whether
// the form starts with it chosen.
func (choice *formChoice) attrs(chosen string) (out string) {
	if chosen != " selected" || choice.value != decodeEntities(stripTags(cleanSpaces(choice.label))) {
		out = ` value="` + escLine(choice.value) + `"`
	}
	if choice.chosen {
		out += chosen
	}
	return out
}

func (f *formField) choicesHTML(help string) (out string) {
	var label, required string

	for i, choice := range f.choices {
		required = ""
		// One radio button makes the question required, and one box itself.
		if f.required && i == 0 && (f.kind == radioField || len(f.choices) == 1) {
			required = " required"
		}
		label = cleanSpaces(choice.label)
		if label == "" && len(f.choices) == 1 {
			label = cleanSpaces(f.label)
		}
		if label == "" {
			label = esc(choice.value)
		}
		out += `<label><input type="` + f.kind + `" name="` + esc(f.name) + `"` + choice.attrs(" checked") + required + "> " + label + "</label>\n"
	}
	if len(f.choices) == 1 && (f.label == "" || f.choices[0].label == "") {
		if help != "" {
			out = strings.Replace(out, "</label>\n", help+"</label>\n", 1)
		}
		return out
	}
	label = firstText(cleanSpaces(f.label), esc(f.title()))
	if help != "" {
		out += strings.TrimSpace(help) + "\n"
	}
	return "<fieldset>\n<legend>" + label + "</legend>\n" + out + "</fieldset>\n"
}

// planForms plans the keys for the Hugo config, once every page has its forms.
func (p *planner) planForms() (err error) {
	var h *HugoForms
	var text, key string
	var used bool

	h = &HugoForms{Action: PermalinksOff, Keys: map[string]string{}}
	p.plan.HugoForms = h
	p.reportUnknownForms()
	p.reportFormAddresses()
	if len(p.plan.Sites) > 0 {
		h.Key = p.plan.Sites[0].Spec.Forms.Key
	}
	for _, f := range p.plan.Forms {
		if f.LeftOut != "" && !f.Dropped {
			p.problem(f.Site, "", "the form %s (%s) is left out of %s: %s; link an e-mail address there instead",
				f.Name, f.Plugin, strings.Join(f.Pages, ", "), f.LeftOut)
		}
		if f.LeftOut != "" || f.Dropped {
			continue
		}
		key = p.specOf(f.Site).Forms.KeyFor(f.Name)
		used = used || key != ""
		if key != h.Key {
			h.Keys[f.Name] = key
		}
	}
	if !used {
		goto end
	}
	h.Action = PermalinksManual
	h.ConfigFile, text, h.Reason, err = p.plan.findHugoConfig()
	if err != nil || h.Reason != "" {
		goto end
	}
	switch {
	case strings.Contains(text, h.Block()):
		h.Action = PermalinksPresent
	case strings.Contains(text, formsMarker):
		h.Reason = h.ConfigFile + " has keys from an earlier run, edited or out of date"
	case reFormsKey.MatchString(text):
		h.Reason = h.ConfigFile + " already has settings for valjean"
	case isYAMLConfig(h.ConfigFile) && reYAMLParams.MatchString(text), !isYAMLConfig(h.ConfigFile) && reInlineParams.MatchString(text):
		h.Reason = h.ConfigFile + " already sets params, which these lines belong in"
	default:
		h.Action = PermalinksAppend
	}
end:
	return err
}

func (p *planner) specOf(key string) (spec *sitespec.Spec) {
	for _, sp := range p.plan.Sites {
		if sp.Spec.Key == key {
			spec = sp.Spec
			break
		}
	}
	return spec
}

// reportUnknownForms says which forms the site file names that no page shows.
func (p *planner) reportUnknownForms() {
	for _, sp := range p.plan.Sites {
		var names, unknown []string

		for _, f := range p.plan.Forms {
			if f.Site == sp.Spec.Key {
				names = append(names, f.Name)
			}
		}
		for name := range sp.Spec.Forms.Each {
			if !slices.Contains(names, name) {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) == 0 {
			continue
		}
		sort.Strings(unknown)
		p.problem(sp.Spec.Key, "", "forms: in the site file lists forms that no page shows: %s; the pages show: %s",
			strings.Join(unknown, ", "), firstText(strings.Join(names, ", "), "none"))
	}
}

// reportFormAddresses warns of forms that went to different addresses and now
// share a key, which e-mails one address.
func (p *planner) reportFormAddresses() {
	for _, sp := range p.plan.Sites {
		var list, addresses []string
		var to string

		for _, f := range p.plan.Forms {
			to = strings.ToLower(strings.Join(f.To, ", "))
			if f.Site != sp.Spec.Key || f.LeftOut != "" || f.Dropped || to == "" || sp.Spec.Forms.Each[f.Name].OwnKey() != "" {
				continue
			}
			list = append(list, f.Name+" ("+to+")")
			if !slices.Contains(addresses, to) {
				addresses = append(addresses, to)
			}
		}
		if len(addresses) > 1 {
			p.problem(sp.Spec.Key, "", "these forms went to different addresses, and one key e-mails one address: %s; "+
				"to keep them apart, get a key for each address and set it under forms: each: in the site file", strings.Join(list, ", "))
		}
	}
}

// writeForms appends the keys to the Hugo config when planned.
func (plan *Plan) writeForms(result *WriteResult) (err error) {
	if plan.HugoForms == nil || plan.HugoForms.Action != PermalinksAppend {
		goto end
	}
	err = plan.appendHugoConfig(plan.HugoForms.ConfigFile, plan.HugoForms.Block())
	if err != nil {
		goto end
	}
	result.FormsAdded = true
	if !containsStr(result.Files, plan.HugoForms.ConfigFile) {
		result.Files = append(result.Files, plan.HugoForms.ConfigFile)
	}
end:
	return err
}

// convertForm converts the form that a form plugin's block shows. The caller
// leaves out a block that kept its own HTML or a shortcode.
func (c *converter) convertForm(src string, b *block) (text string) {
	var keep func()

	if b.name == jetpackFormBlock {
		text, keep = c.placeJetpackForm(src, b)
	} else {
		text, keep = c.placeOldForm(formPluginOf(b.name), blockFormID(b))
	}
	keep()
	return text
}

// blockFormID is the ID of the form a plugin's block shows.
func blockFormID(b *block) (id string) {
	for _, key := range []string{"formId", "formID", "form_id", "id", "module_id", "selectedForm", "form"} {
		id = b.text(key)
		if id == "" && b.number(key) > 0 {
			id = b.count(key, 0)
		}
		if id != "" {
			break
		}
	}
	return id
}

// siteHasForm reports whether a post shows a form that may convert, for the
// site file that init writes. It reads no page of the old site.
func siteHasForm(site *wpsrc.Site, content string) (has bool) {
	var f *Form

	has = false
	replaceBlocks(content, func(b *block) (text string, ok bool) {
		if !reFormBlock.MatchString(b.name) || b.name != jetpackFormBlock && keepsForm(b.inner(content)) {
			return text, ok
		}
		f = nil
		if b.name == jetpackFormBlock {
			f = readJetpackBlock(site, content, b)
			f.finish()
		}
		has = has || f == nil && !reSignUp.MatchString(b.name) || f != nil && f.LeftOut == ""
		return text, true
	})
	for _, m := range reShortcode.FindAllStringSubmatchIndex(content, -1) {
		if has {
			break
		}
		sc := shortcode{start: m[0], tagEnd: m[1], end: m[1], name: content[m[2]:m[3]]}
		if formShortcodes[sc.name] == "" {
			continue
		}
		if m[4] >= 0 {
			sc.attrs = content[m[4]:m[5]]
		}
		sc.findEnd(content, nil)
		f = readShortcodeForm(site, sc)
		if f != nil {
			f.finish()
		}
		has = f == nil || f.LeftOut == ""
	}
	return has
}
