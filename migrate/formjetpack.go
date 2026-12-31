package migrate

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/wpsrc"
)

const (
	jetpackForms     = "Jetpack"
	jetpackFormBlock = "jetpack/contact-form"
	// jetpackFormType holds a form that several pages can show.
	jetpackFormType = "jetpack_form"
	fieldBlock      = "jetpack/field-"
)

// jetpackFields maps Jetpack's kinds of field to the new form's.
var jetpackFields = map[string]string{
	"text": "text", "name": "text", "email": "email", "url": "url", "date": "date", "telephone": "tel", "phone": "tel", "number": "number",
	"slider": "range", "time": "time", "textarea": textareaField, "checkbox": checkboxField, "consent": checkboxField, "hidden": hiddenField,
	"checkbox-multiple": checkboxField, "radio": radioField, "select": selectField, "subject": "text",
}

// jetpackLabels are the labels Jetpack gives fields that have none.
var jetpackLabels = map[string]string{
	"text": "Text", "name": "Name", "email": "Email", "url": "Website", "date": "Date", "telephone": "Phone", "phone": "Phone", "number": "Number",
	"textarea": "Message", "checkbox-multiple": "Choose several options", "radio": "Choose one option", "select": "Select one", "time": "Time",
	"subject": "Subject",
}

// jetpackUnsupported says what stops a form with one of these fields.
var jetpackUnsupported = map[string]string{
	"file": "a file upload", "rating": "a star rating", "image-select": "a choice of pictures",
}

const (
	jetpackImplicitConsent = "By submitting your information, you're giving us permission to email you. You may unsubscribe at any time."
	jetpackExplicitConsent = "Can we send you an email from time to time?"
)

// reContactField is a field of Jetpack's first forms, which were shortcodes.
var reContactField = regexp.MustCompile(`\[contact-field(\s[^\]]*?)?/?\](?:\s*\[/contact-field\])?`)

// placeJetpackForm shows a form that a Jetpack block holds or refers to.
func (c *converter) placeJetpackForm(src string, b *block) (text string, keep func()) {
	var site *wpsrc.Site
	var id string

	site = c.entry.site.Source.Site
	id = "jetpack " + src[b.start:b.end]
	if b.number("ref") > 0 {
		id = "jetpack form " + strconv.Itoa(b.number("ref"))
	}
	return c.placeForm(id, func() (f *Form) {
		f = readJetpackBlock(site, src, b)
		if f.LeftOut == noFormInSources {
			f = c.readPageForm(jetpackForms, "")
		}
		return f
	})
}

// noFormInSources is why a form isn't in a page until the old site's page is
// read.
const noFormInSources = "your export doesn't have its fields"

// readJetpackBlock reads a form from its block, or from the form it refers to.
func readJetpackBlock(site *wpsrc.Site, src string, b *block) (f *Form) {
	var post *wpsrc.Post
	var inside *block

	f = &Form{Plugin: jetpackForms, LeftOut: noFormInSources}
	if b.number("ref") == 0 {
		f = readJetpackForm(site, src, b)
		goto end
	}
	post = site.Posts[b.number("ref")]
	if post == nil || post.Type != jetpackFormType || post.Status != wpsrc.PublishStatus {
		goto end
	}
	src = post.Content
	replaceBlocks(src, func(one *block) (text string, ok bool) {
		if one.name == jetpackFormBlock && one.number("ref") == 0 && inside == nil {
			inside = one
		}
		return text, one.name == jetpackFormBlock
	})
	if inside == nil {
		goto end
	}
	f = readJetpackForm(site, src, inside)
	f.Title = pageTitle(post)
end:
	return f
}

func readJetpackForm(site *wpsrc.Site, src string, b *block) (f *Form) {
	var fs formSource

	f = &Form{Plugin: jetpackForms, Title: b.text("formTitle")}
	fs.html = f.jetpackHTML(&fs, src, b.children, b.innerStart, b.innerEnd)
	f.addContactFields(&fs)
	if len(fs.fields) == 0 && cleanSpaces(stripTags(fs.html)) == "" {
		f.addJetpackDefaults(&fs)
	}
	f.finishJetpack(site, fs, map[string]string{
		"to": b.text("to"), "subject": b.text("subject"),
		"button":   firstText(b.text("submitButtonText"), b.text("submit_button_text")),
		"redirect": b.text("customThankyouRedirect"), "heading": b.text("customThankyouHeading"), "message": b.text("customThankyouMessage"),
		"after": firstText(b.text("customThankyou"), b.text("confirmationType")),
	})
	return f
}

// readJetpackShortcode reads a form of Jetpack's first kind.
func readJetpackShortcode(site *wpsrc.Site, sc shortcode) (f *Form) {
	var fs formSource
	var a map[string]string

	a, _ = parseAttributes(sc.attrs)
	f = &Form{Plugin: jetpackForms, Title: a["title"]}
	fs = formSource{html: sc.content, lines: true}
	f.addContactFields(&fs)
	if len(fs.fields) == 0 {
		f.addJetpackDefaults(&fs)
	}
	f.finishJetpack(site, fs, map[string]string{
		"to": contactText(a["to"]), "subject": contactText(a["subject"]), "button": contactText(a["submit_button_text"]),
		"redirect": a["customthankyouredirect"], "message": contactText(a["customthankyoumessage"]), "after": a["customthankyou"],
	})
	return f
}

// finishJetpack reads the form's parts and what its settings say.
func (f *Form) finishJetpack(site *wpsrc.Site, fs formSource, set map[string]string) {
	var unsupported []string
	var blog string

	f.parts, unsupported = readFormParts(fs)
	f.unsupported = append(f.unsupported, unsupported...)
	f.To = reAddress.FindAllString(set["to"], -1)
	if len(f.To) == 0 && set["to"] == "" {
		f.note("it had no address of its own, so WordPress sent its messages to whoever wrote the page")
	}
	f.noteCopies()
	f.subject = set["subject"]
	blog = decodeEntities(site.Options[wpsrc.BlogNameOption])
	if f.subject == "" && blog != "" {
		f.subject, f.pageSubject = "["+blog+"]", true
	}
	if set["after"] == "redirect" {
		f.redirect = set["redirect"]
	} else {
		f.thanks = cleanSpaces(oneLine(set["heading"]) + " " + oneLine(set["message"]))
	}
	if set["button"] != "" && !f.hasButton() {
		f.parts = append(f.parts, formPart{field: &formField{kind: buttonField, value: oneLine(set["button"])}})
	}
}

func (f *Form) hasButton() (has bool) {
	for _, part := range f.parts {
		has = has || part.field != nil && part.field.kind == buttonField
	}
	return has
}

// addJetpackDefaults adds the fields Jetpack shows in a form without any.
func (f *Form) addJetpackDefaults(fs *formSource) {
	fs.html += f.addJetpackField(fs, map[string]string{"type": "name", "required": "1"}, nil)
	fs.html += f.addJetpackField(fs, map[string]string{"type": "email", "required": "1"}, nil)
	fs.html += f.addJetpackField(fs, map[string]string{"type": "url"}, nil)
	fs.html += f.addJetpackField(fs, map[string]string{"type": "textarea"}, nil)
}

// jetpackHTML is the saved HTML of a form's blocks between two places, with a
// stand-in for each field.
func (f *Form) jetpackHTML(fs *formSource, src string, blocks []*block, from, to int) string {
	var b strings.Builder
	var kind string
	var ok bool

	for _, bl := range blocks {
		b.WriteString(src[from:bl.start])
		from = bl.end
		kind, ok = strings.CutPrefix(bl.name, fieldBlock)
		switch {
		case ok:
			b.WriteString(f.jetpackField(fs, bl, kind))
		case bl.name == "jetpack/button":
			b.WriteString("<div>" + fs.add(&formField{kind: buttonField, value: oneLine(firstText(bl.text("text"), "Submit"))}) + "</div>")
		case strings.HasPrefix(bl.name, "jetpack/form-"):
			f.unsupported = appendNew(f.unsupported, "several steps")
		case !bl.empty:
			b.WriteString(f.jetpackHTML(fs, src, bl.children, bl.innerStart, bl.innerEnd))
		case !reThemeBlock.MatchString(bl.name):
			f.unsupported = appendNew(f.unsupported, "the block "+bl.name)
		}
	}
	b.WriteString(src[from:to])
	return b.String()
}

func appendNew(list []string, s string) []string {
	if !containsStr(list, s) {
		list = append(list, s)
	}
	return list
}

// find is the first block of a name inside b, or nil.
func (b *block) find(name string) (found *block) {
	for _, child := range b.children {
		if child.name == name {
			found = child
		} else {
			found = child.find(name)
		}
		if found != nil {
			break
		}
	}
	return found
}

// jetpackField is the stand-in for a field block.
func (f *Form) jetpackField(fs *formSource, b *block, kind string) (out string) {
	var a map[string]string
	var label, input *block
	var logic map[string]any
	var options []string
	var on bool

	logic, _ = b.attrs["conditionalLogic"].(map[string]any)
	on, _ = logic["enabled"].(bool)
	if on {
		f.unsupported = appendNew(f.unsupported, "a field that depends on another answer")
		goto end
	}
	a = map[string]string{
		"type": kind, "label": b.text("label"), "placeholder": b.text("placeholder"), "default": attrText(b, "defaultValue"),
		"min": attrText(b, "min"), "max": attrText(b, "max"), "step": attrText(b, "step"), "requiredtext": b.text("requiredText"),
		"required": b.flag("required"), "id": b.text("id"), "togglelabel": b.text("toggleLabel"), "consenttype": b.text("consentType"),
		"implicitconsentmessage": b.text("implicitConsentMessage"), "explicitconsentmessage": b.text("explicitConsentMessage"),
	}
	label = b.find("jetpack/label")
	if label != nil {
		a["label"] = firstText(label.text("label"), a["label"])
		a["requiredtext"] = firstText(label.text("requiredText"), a["requiredtext"])
	}
	for _, name := range []string{"jetpack/input", "jetpack/phone-input", "jetpack/input-range"} {
		input = b.find(name)
		if input == nil {
			continue
		}
		for _, key := range []string{"placeholder", "min", "max", "step"} {
			a[key] = firstText(attrText(input, key), a[key])
		}
	}
	options = jetpackOptions(b)
	out = f.addJetpackField(fs, a, options)
end:
	return out
}

// attrText is an attribute as text, whether a string or a number.
func attrText(b *block, key string) (s string) {
	switch v := b.attrs[key].(type) {
	case string:
		s = v
	case float64:
		s = strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		s = b.flag(key)
	}
	return s
}

// jetpackOptions are the answers a field offers, in any of the three ways
// Jetpack has saved them.
func jetpackOptions(b *block) (options []string) {
	var list []any
	var one map[string]any
	var s string
	var walk func(b *block)

	walk = func(b *block) {
		for _, child := range b.children {
			switch child.name {
			case "jetpack/option", "jetpack/field-option-checkbox", "jetpack/field-option-radio":
				if child.text("label") != "" {
					options = append(options, oneLine(child.text("label")))
				}
			}
			walk(child)
		}
	}
	walk(b)
	if options != nil {
		goto end
	}
	list, _ = b.attrs["options"].([]any)
	for _, v := range list {
		s, _ = v.(string)
		one, _ = v.(map[string]any)
		if one != nil {
			s, _ = one["label"].(string)
		}
		if strings.TrimSpace(s) != "" {
			options = append(options, oneLine(s))
		}
	}
end:
	return options
}

// addJetpackField adds a field and returns its stand-in, in a block of its own.
func (f *Form) addJetpackField(fs *formSource, a map[string]string, options []string) (out string) {
	var field *formField
	var kind, label, standard string

	kind = a["type"]
	if jetpackFields[kind] == "" {
		f.unsupported = appendNew(f.unsupported, firstText(jetpackUnsupported[kind], "the field "+kind))
		goto end
	}
	label = inlineHTML(firstText(a["label"], jetpackLabels[kind]))
	field = &formField{
		kind: jetpackFields[kind], name: a["id"], label: label, placeholder: decodeEntities(a["placeholder"]),
		required: isTrue(a["required"]), value: a["default"],
	}
	if kind == "name" {
		field.name = "name"
	}
	for _, key := range []string{"min", "max", "step"} {
		if field.kind == "number" || field.kind == "range" {
			field.limit(key, a[key])
		}
	}
	if field.required && kind != "consent" && kind != "hidden" && field.label != "" {
		field.label += " " + esc(firstText(a["requiredtext"], "(required)"))
	}
	switch {
	case kind == "hidden":
		field.name = firstText(a["id"], a["label"])
	case kind == "consent" && a["consenttype"] != "explicit":
		out = "<p>" + inlineHTML(firstText(a["implicitconsentmessage"], jetpackImplicitConsent)) + "</p>" +
			fs.add(&formField{kind: hiddenField, name: "consent", value: "Yes"})
		goto end
	case kind == "consent":
		field.name, field.label = "consent", ""
		field.choices = []*formChoice{{label: inlineHTML(firstText(a["explicitconsentmessage"], jetpackExplicitConsent)), value: "Yes"}}
	case kind == "checkbox":
		field.choices = []*formChoice{{label: field.label, value: "Yes", chosen: isTrue(a["default"])}}
		field.label, field.name, field.value = "", firstText(a["id"], slugOf(oneLine(label))), ""
	case field.hasChoices() || kind == "select":
		if len(options) == 0 {
			f.unsupported = appendNew(f.unsupported, "a question without answers")
			goto end
		}
		if kind == "select" {
			standard = decodeEntities(firstText(a["togglelabel"], a["placeholder"], "Select an option"))
			field.placeholder = ""
			field.choices = append(field.choices, &formChoice{label: esc(standard)})
		}
		for _, o := range options {
			field.choices = append(field.choices, &formChoice{label: esc(o), value: o, chosen: o == a["default"]})
		}
		field.value = ""
	}
	out = "<div>" + fs.add(field) + "</div>"
end:
	return out
}

// addContactFields swaps the [contact-field] shortcodes in a form for
// stand-ins.
func (f *Form) addContactFields(fs *formSource) {
	fs.html = reContactField.ReplaceAllStringFunc(fs.html, func(m string) string {
		var a map[string]string
		var options []string

		a, _ = parseAttributes(strings.TrimSuffix(reContactField.FindStringSubmatch(m)[1], "/"))
		for key := range a {
			a[key] = contactText(a[key])
		}
		a["type"] = firstText(a["type"], "text")
		for _, o := range strings.Split(a["options"], ",") {
			if strings.TrimSpace(o) != "" {
				options = append(options, contactComma(strings.TrimSpace(o)))
			}
		}
		return f.addJetpackField(fs, a, options)
	})
}

// contactText undoes how Jetpack wrote a setting in a shortcode.
func contactText(s string) string {
	return decodeCommaless(strings.NewReplacer("%26", "&", "%25", "%").Replace(s))
}

// decodeCommaless decodes entities, but not a comma's, which tells one that is
// part of an answer from one between two.
func decodeCommaless(s string) string {
	const mark = "\x00"

	s = strings.ReplaceAll(s, "&#x002c;", mark)
	return strings.ReplaceAll(decodeEntities(s), mark, "&#x002c;")
}

func contactComma(s string) string {
	return strings.ReplaceAll(s, "&#x002c;", ",")
}
