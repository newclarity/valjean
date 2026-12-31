package migrate

import (
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
)

// fieldTag stands in a form's HTML for a field its reader already understood.
// Its n attribute is the field's place in formSource.fields.
const fieldTag = "valjean-field"

// Kinds of formField that aren't a type of <input>.
const (
	textareaField = "textarea"
	selectField   = "select"
	checkboxField = "checkbox"
	radioField    = "radio"
	hiddenField   = "hidden"
	buttonField   = "button"
	// droppedField is an old spam check: it goes, and so does its label.
	droppedField = "dropped"
)

var (
	reSpaces = regexp.MustCompile(`[\s\x{00a0}]+`)
	reWordy  = regexp.MustCompile(`[\p{L}\p{N}]`)
	// reSpamCheck is the name, class or ID of a spam check, which the new
	// form replaces with its own.
	reSpamCheck = regexp.MustCompile(`(?i)honey-?pot|captcha|turnstile|akismet|ak_hp|cf7ic|cf7sr|gform_validation_container|hpsf|_fluent_sf|frm_verify|(?:^|[\s_-])hp(?:[\s_-]|$)`)
	// reLeaveEmpty is the label of a field that only a robot fills in.
	reLeaveEmpty = regexp.MustCompile(`(?i)leave (?:this|the)?\s*(?:field)?\s*(?:blank|empty)|do not fill|if you(?:'|’)?(?: a)?re human`)
	// reDependent marks a field that shows up depending on another answer.
	reDependent = regexp.MustCompile(`(?i)wpforms-conditional|has_conditional_logic|has-conditions|frm_logic|ff_excluded|forminator-hidden|gfield_visibility_hidden|jetpack-field-conditional`)
	// reManySteps marks a form shown in several steps.
	reManySteps = regexp.MustCompile(`(?i)gform_page\b|wpforms-pagebreak|wpforms-page-indicator|ff-step\b|ff-step-|frm_page_bar|frm_next_page|forminator-pagination|evf-multi-?step|wpcf7-multistep|jetpack-form-step`)
	// rePayment marks a field that takes money.
	rePayment   = regexp.MustCompile(`(?i)wpforms-(?:payment|stripe|paypal|square)|ginput_(?:product|total|quantity|card|stripe)|gfield_price|ff_?payment|ff-stripe|frm_stripe|stripe-?card|paypal-button|forminator-(?:stripe|paypal)`)
	reDateField = regexp.MustCompile(`(?i)datepicker|flatpickr|date-?picker|jp-contact-form-date|wpforms-field-date-time-date`)
	reHiding    = regexp.MustCompile(`(?i)(?:^|;)\s*(?:display\s*:\s*none|visibility\s*:\s*hidden|(?:left|top|text-indent)\s*:\s*-\d{3,})`)
	// reTypedName is a hidden field its form's owner added, not the plugin.
	reTypedName = regexp.MustCompile(`^(?:input_\d|wpforms\[fields\]|item_meta\[|form_fields\[|hidden-\d)`)
	// rePlainName is a field name worth keeping: words, not a plugin's code.
	rePlainName = regexp.MustCompile(`^[a-z]{2,}(?:[-_][a-z]+)*$`)
)

// maxLabel is the longest text before a field, in another block, that is
// taken for the field's label.
const maxLabel = 100

// formChoice is one of the answers a field offers.
type formChoice struct {
	// label is HTML; value is what is sent.
	label, value string
	chosen       bool
}

// formField is one field of a form.
type formField struct {
	kind string // textareaField and so on, or a type of <input>
	name string
	id   string
	// label and help are HTML.
	label, help string
	value       string
	placeholder string
	aria        string
	helpID      string
	required    bool
	choices     []*formChoice
	// limits are the attributes that check an answer, such as min and max.
	limits [][2]string
}

func (f *formField) hasChoices() bool {
	return f.kind == checkboxField || f.kind == radioField
}

func (f *formField) limit(name, value string) {
	if value != "" {
		f.limits = append(f.limits, [2]string{name, value})
	}
}

// formPart is a field, or a piece of text between the fields.
type formPart struct {
	field *formField
	// text is HTML, and tag its element.
	text, tag string
}

// formSource is a form's HTML as its reader found it.
type formSource struct {
	html   string
	fields []*formField
	// lines is set when a line break in the HTML shows as one.
	lines bool
	// page is set for HTML a WordPress site sent, which holds the plugin's own
	// hidden fields and scripts.
	page bool
}

// What a formEvent is.
const (
	textEvent = iota
	lineEvent
	blockEvent
	fieldEvent
)

// formEvent is one step of reading a form from start to end.
type formEvent struct {
	kind  int
	html  string
	label bool   // the text is in a <label> or <legend>
	tag   string // the heading the text is in
	id    string
	field *formField
	used  bool
}

func (ev *formEvent) isText() bool {
	return ev.kind == textEvent && !ev.used
}

// formWalker reads a form's HTML into fields and the text between them.
type formWalker struct {
	src         formSource
	events      []*formEvent
	labels      map[string]string // the ID of a field → its <label>
	texts       map[string]*formEvent
	ids         map[string]bool
	groups      map[string]*formField
	choice      *formChoice // the choice whose label comes next
	heading     string
	unsupported []string
}

// readFormParts reads a form. unsupported says what in it can't be converted.
func readFormParts(src formSource) (parts []formPart, unsupported []string) {
	var root *xhtml.Node
	var err error

	root, err = xhtml.Parse(strings.NewReader(src.html))
	if err != nil {
		unsupported = []string{"HTML that Valjean can't read"}
		goto end
	}
	parts, unsupported = readFormNode(root, src)
end:
	return parts, unsupported
}

func readFormNode(root *xhtml.Node, src formSource) (parts []formPart, unsupported []string) {
	var w *formWalker

	w = &formWalker{
		src: src, labels: map[string]string{}, texts: map[string]*formEvent{},
		ids: map[string]bool{}, groups: map[string]*formField{},
	}
	for n := range root.Descendants() {
		if isControl(n) {
			w.ids[attrOf(n, "id")] = true
		}
	}
	w.children(root)
	parts = w.parts()
	return parts, w.unsupported
}

func attrOf(n *xhtml.Node, name string) (value string) {
	for _, a := range n.Attr {
		if a.Key == name {
			value = a.Val
			break
		}
	}
	return value
}

func hasAttr(n *xhtml.Node, name string) bool {
	return slices.ContainsFunc(n.Attr, func(a xhtml.Attribute) bool { return a.Key == name })
}

func isControl(n *xhtml.Node) bool {
	return n.Type == xhtml.ElementNode && slices.Contains([]string{"input", "select", "textarea", "button", fieldTag}, n.Data)
}

// controls are the fields inside n that a visitor sees.
func controls(n *xhtml.Node) (found []*xhtml.Node) {
	for d := range n.Descendants() {
		if isControl(d) && attrOf(d, "type") != "hidden" {
			found = append(found, d)
		}
	}
	return found
}

func (w *formWalker) reject(what string) {
	if !slices.Contains(w.unsupported, what) {
		w.unsupported = append(w.unsupported, what)
	}
}

func (w *formWalker) children(n *xhtml.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.walk(c)
	}
}

func (w *formWalker) mark(kind int) {
	w.choice = nil
	if len(w.events) > 0 && w.events[len(w.events)-1].kind == blockEvent {
		return
	}
	w.events = append(w.events, &formEvent{kind: kind})
}

// addText adds HTML to the text being read, or to a choice's label.
func (w *formWalker) addText(s string) {
	var last *formEvent

	if w.choice != nil {
		w.choice.label += s
		return
	}
	if len(w.events) > 0 {
		last = w.events[len(w.events)-1]
	}
	if last == nil || last.kind != textEvent || last.label || last.tag != w.heading {
		if strings.TrimSpace(s) == "" {
			return
		}
		last = &formEvent{kind: textEvent, tag: w.heading}
		w.events = append(w.events, last)
	}
	last.html += s
}

// blockElements start on a new line of their own.
var blockElements = map[string]bool{
	"p": true, "div": true, "ul": true, "ol": true, "li": true, "table": true, "tbody": true, "thead": true, "tr": true, "td": true, "th": true,
	"section": true, "article": true, "header": true, "footer": true, "fieldset": true, "blockquote": true, "dl": true, "dt": true, "dd": true,
	"hr": true, "form": true, "figure": true, "center": true, "aside": true, "address": true, "main": true,
}

// inlineElements stay in a label or a text, without their attributes.
var inlineElements = map[string]bool{"a": true, "strong": true, "b": true, "em": true, "i": true, "code": true, "sup": true, "sub": true, "u": true}

func (w *formWalker) walk(n *xhtml.Node) {
	if n.Type == xhtml.TextNode {
		w.text(n.Data)
		return
	}
	if n.Type != xhtml.ElementNode {
		w.children(n)
		return
	}
	if w.leavesOut(n) {
		return
	}
	switch {
	case n.Data == fieldTag:
		w.field(w.src.fields[atoi(attrOf(n, "n"))])
	case isControl(n):
		w.control(n)
	case n.Data == "br":
		w.mark(lineEvent)
	case n.Data == "label":
		w.label(n)
	case n.Data == "legend":
		w.mark(blockEvent)
		w.events = append(w.events, &formEvent{kind: textEvent, html: w.inline(n), label: true, id: attrOf(n, "id")})
		w.mark(blockEvent)
	case n.Data == "img":
		w.addText(imageHTML(n))
	case inlineElements[n.Data] && len(controls(n)) == 0:
		w.addText(w.inlineElement(n))
	case len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6':
		w.mark(blockEvent)
		w.heading = n.Data
		w.children(n)
		w.heading = ""
		w.mark(blockEvent)
	case blockElements[n.Data]:
		w.mark(blockEvent)
		w.container(n)
		w.mark(blockEvent)
	default:
		w.container(n)
	}
}

// container reads an element's content, and remembers its text by ID, which
// a field may name as its label or its help.
func (w *formWalker) container(n *xhtml.Node) {
	var at int

	at = len(w.events)
	w.children(n)
	if attrOf(n, "id") != "" && len(w.events) == at+1 && w.events[at].kind == textEvent {
		w.texts[attrOf(n, "id")] = w.events[at]
	}
}

// leavesOut reports whether an element and its content are no part of the new
// form. It rejects the form for what can't be left out.
func (w *formWalker) leavesOut(n *xhtml.Node) (out bool) {
	var marks string
	var hidden, holds, few bool

	switch n.Data {
	case "style", "noscript", "template", "link", "meta", "title", "svg":
		return true
	case "script":
		if !w.src.page {
			w.reject("a script")
		}
		return true
	case "iframe", "object", "embed":
		if !w.src.page {
			w.reject("an embedded page")
		}
		return true
	case "canvas":
		w.reject("a signature or drawing")
		return true
	}
	if n.Data == fieldTag || n.Data == "html" || n.Data == "head" || n.Data == "body" {
		return false
	}
	marks = attrOf(n, "class") + " " + attrOf(n, "id") + " " + attrOf(n, "name")
	holds = isControl(n) || len(controls(n)) > 0
	// A plugin may well mark the whole form as one that has a spam check.
	few = n.Data != "form" && len(controls(n)) <= 2
	hidden = n.Data != "input" && (hasAttr(n, "hidden") || reHiding.MatchString(attrOf(n, "style")))
	switch {
	case few && reSpamCheck.MatchString(marks):
		out = true
	case !holds:
		out = hidden || strings.Contains(marks, "screen-reader-response") ||
			strings.Contains(marks, "screen-reader-text") && n.Data != "label" && n.Data != "legend"
	case few && (reLeaveEmpty.MatchString(textOf(n)) || robotOnly(controls(n))):
		out = true
	case w.src.page && reDependent.MatchString(marks):
		w.reject("a field that depends on another answer")
		out = true
	case few && hidden && (attrOf(n, "aria-hidden") == "true" || reHiding.MatchString(attrOf(n, "style")) && !strings.Contains(attrOf(n, "style"), "none")):
		// People can't see it, so it only catches robots.
		out = true
	case hidden && allButtons(controls(n)):
		out = true
	case hidden:
		w.reject("a field that depends on another answer")
		out = true
	case reManySteps.MatchString(marks):
		w.reject("several steps")
	case rePayment.MatchString(marks):
		w.reject("a payment")
	}
	return out
}

// robotOnly reports whether all these fields are kept from the keyboard and
// from screen readers, so that only a robot fills them in.
func robotOnly(nodes []*xhtml.Node) (only bool) {
	only = len(nodes) > 0
	for _, n := range nodes {
		only = only && attrOf(n, "tabindex") == "-1" && attrOf(n, "aria-hidden") == "true"
	}
	return only
}

func allButtons(nodes []*xhtml.Node) (all bool) {
	all = true
	for _, n := range nodes {
		if n.Data != "button" && !slices.Contains([]string{"submit", "button", "reset", "image"}, attrOf(n, "type")) {
			all = false
		}
	}
	return all
}

// textOf is an element's text, without its HTML.
func textOf(n *xhtml.Node) string {
	var b strings.Builder

	for d := range n.Descendants() {
		if d.Type == xhtml.TextNode && d.Parent.Data != "script" && d.Parent.Data != "style" && d.Parent.Data != "option" {
			b.WriteString(d.Data)
		}
	}
	return cleanSpaces(b.String())
}

func cleanSpaces(s string) string {
	return strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
}

func (w *formWalker) text(s string) {
	if !w.src.lines {
		w.addText(esc(s))
		return
	}
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			w.mark(lineEvent)
		}
		w.addText(esc(line))
	}
}

// inline is an element's content as HTML for a label, without any field in it.
func (w *formWalker) inline(n *xhtml.Node) string {
	var b strings.Builder

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == xhtml.TextNode:
			b.WriteString(esc(c.Data))
		case c.Type != xhtml.ElementNode, isControl(c), c.Data == "script", c.Data == "style", c.Data == "svg":
		case hasAttr(c, "hidden") || reHiding.MatchString(attrOf(c, "style")):
		case inlineElements[c.Data]:
			b.WriteString(w.inlineElement(c))
		case c.Data == "img":
			b.WriteString(imageHTML(c))
		case c.Data == "br" || blockElements[c.Data]:
			b.WriteString(" " + w.inline(c) + " ")
		default:
			b.WriteString(w.inline(c))
		}
	}
	return b.String()
}

func (w *formWalker) inlineElement(n *xhtml.Node) (out string) {
	var href string
	var u *url.URL
	var err error

	out = w.inline(n)
	if n.Data != "a" {
		if strings.TrimSpace(out) != "" {
			out = "<" + n.Data + ">" + out + "</" + n.Data + ">"
		}
		goto end
	}
	href = strings.TrimSpace(attrOf(n, "href"))
	u, err = url.Parse(href)
	if href == "" || err != nil || !slices.Contains([]string{"", "http", "https", "mailto", "tel"}, strings.ToLower(u.Scheme)) {
		goto end
	}
	out = `<a href="` + esc(href) + `">` + out + "</a>"
end:
	return out
}

func imageHTML(n *xhtml.Node) (out string) {
	if attrOf(n, "src") != "" && !strings.HasPrefix(attrOf(n, "src"), "data:") {
		out = `<img src="` + esc(attrOf(n, "src")) + `" alt="` + esc(attrOf(n, "alt")) + `">`
	}
	return out
}

// label reads a <label>, around its field or beside it.
func (w *formWalker) label(n *xhtml.Node) {
	var inside []*xhtml.Node
	var text, before, after string
	var at int
	var f *formField
	var choice *formChoice
	var raw bool

	inside = controls(n)
	text = w.inline(n)
	switch {
	case len(inside) == 0 && w.ids[attrOf(n, "for")] && attrOf(n, "for") != "":
		w.labels[attrOf(n, "for")] = text
	case len(inside) == 0 && cleanSpaces(text) != "":
		w.choice = nil
		w.events = append(w.events, &formEvent{kind: textEvent, html: text, label: true, id: attrOf(n, "id")})
	case len(inside) == 1:
		at = len(w.events)
		w.choice = nil
		if w.leavesOut(inside[0]) {
			break
		}
		if inside[0].Data == fieldTag {
			f = w.src.fields[atoi(attrOf(inside[0], "n"))]
			w.field(f)
		} else {
			raw = inside[0].Data == "input" && (attrOf(inside[0], "type") == checkboxField || attrOf(inside[0], "type") == radioField)
			choice = w.control(inside[0])
			if choice != nil {
				choice.label = text
				w.choice = nil
			}
			if len(w.events) > at {
				f = w.events[len(w.events)-1].field
			}
		}
		if raw || f == nil || f.kind == droppedField {
			break
		}
		before, after = w.around(n, inside[0])
		if f.hasChoices() && len(f.choices) == 1 && f.choices[0].label == "" {
			f.choices[0].label = text
			break
		}
		if !reWordy.MatchString(stripTags(before)) {
			before, after = after, ""
		}
		f.label = firstText(before, f.label)
		if f.help == "" && reWordy.MatchString(stripTags(after)) {
			f.help = after
		}
	case len(inside) > 1:
		w.children(n)
	}
}

// around is the text of a label before and after its field.
func (w *formWalker) around(label, field *xhtml.Node) (before, after string) {
	const cut = "\x00"
	var marker *xhtml.Node

	marker = &xhtml.Node{Type: xhtml.TextNode, Data: cut}
	field.Parent.InsertBefore(marker, field)
	before, after, _ = strings.Cut(w.inline(label), html.EscapeString(cut))
	field.Parent.RemoveChild(marker)
	return closeInline(before), closeInline(after)
}

// closeInline drops the tags that cutting HTML in two left without a partner.
func closeInline(s string) string {
	if strings.Count(s, "</") != strings.Count(s, "<")-strings.Count(s, "</")-strings.Count(s, "<img") {
		s = stripTags(s)
	}
	return s
}

func (w *formWalker) field(f *formField) {
	w.choice = nil
	w.events = append(w.events, &formEvent{kind: fieldEvent, field: f})
}

// control reads a field that is written as HTML. It returns the choice that a
// box or a radio button adds to its question.
func (w *formWalker) control(n *xhtml.Node) (choice *formChoice) {
	var f *formField
	var typ, name, group string

	name = attrOf(n, "name")
	typ = strings.ToLower(attrOf(n, "type"))
	f = &formField{
		kind: typ, name: name, id: attrOf(n, "id"), value: attrOf(n, "value"),
		placeholder: attrOf(n, "placeholder"), aria: attrOf(n, "aria-label"), helpID: attrOf(n, "aria-describedby"),
		required: hasAttr(n, "required") || attrOf(n, "aria-required") == "true",
	}
	for _, key := range []string{"min", "max", "step", "minlength", "maxlength", "pattern", "autocomplete"} {
		if key != "autocomplete" || !slices.Contains([]string{"off", "on", "new-password", "nope"}, attrOf(n, key)) {
			f.limit(key, attrOf(n, key))
		}
	}
	switch {
	case n.Data == "textarea":
		f.kind, f.value = textareaField, rawTextOf(n)
	case n.Data == "select":
		f.kind = selectField
		if hasAttr(n, "multiple") {
			f.limit("multiple", "multiple")
		}
		f.choices = optionsOf(n)
	case n.Data == "button":
		if typ == "reset" || typ == "button" {
			goto end
		}
		f.kind, f.value = buttonField, textOf(n)
	case typ == "submit" || typ == "image":
		f.kind, f.value = buttonField, firstText(f.value, attrOf(n, "alt"))
	case typ == "reset" || typ == "button":
		goto end
	case typ == "file":
		w.reject("a file upload")
		goto end
	case typ == "password":
		w.reject("a password")
		goto end
	case typ == hiddenField:
		if name == "" || w.src.page && (f.value == "" || !reTypedName.MatchString(name)) {
			goto end
		}
	case typ == checkboxField || typ == radioField:
		choice = &formChoice{value: f.value, chosen: hasAttr(n, "checked")}
		if f.id != "" && w.labels[f.id] != "" {
			choice.label = w.labels[f.id]
		}
		group = typ + " " + choiceGroup(name)
		if name != "" && w.groups[group] != nil {
			w.groups[group].choices = append(w.groups[group].choices, choice)
			w.groups[group].required = w.groups[group].required || f.required && typ == radioField
			w.nameChoice(choice, f.id)
			goto end
		}
		f.choices, f.value = []*formChoice{choice}, ""
		w.groups[group] = f
		w.field(f)
		w.nameChoice(choice, f.id)
		goto end
	case typ == "date" || reDateField.MatchString(attrOf(n, "class")):
		// The browser shows a calendar and the way to write a date.
		f.kind, f.placeholder = "date", ""
	case !slices.Contains([]string{"email", "url", "tel", "number", "range", "time", "month", "week", "datetime-local", "color"}, typ):
		f.kind = "text"
	}
	w.field(f)
end:
	return choice
}

// nameChoice remembers which choice the text that comes next is the label of.
func (w *formWalker) nameChoice(choice *formChoice, id string) {
	w.choice = nil
	if choice.label != "" {
		return
	}
	if id != "" {
		// Its <label> may still come.
		w.src.fields = append(w.src.fields, &formField{id: id, choices: []*formChoice{choice}})
		return
	}
	w.choice = choice
}

// choiceGroup is the name that the boxes of one question share.
func choiceGroup(name string) string {
	name = strings.TrimSuffix(name, "[]")
	if strings.HasPrefix(name, "input_") {
		name, _, _ = strings.Cut(name, ".")
	}
	return name
}

func rawTextOf(n *xhtml.Node) string {
	var b strings.Builder

	for d := range n.Descendants() {
		if d.Type == xhtml.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

func optionsOf(n *xhtml.Node) (choices []*formChoice) {
	var text string
	var choice *formChoice

	for d := range n.Descendants() {
		if d.Type != xhtml.ElementNode || d.Data != "option" {
			continue
		}
		text = cleanSpaces(rawTextOf(d))
		choice = &formChoice{label: esc(text), value: text, chosen: hasAttr(d, "selected")}
		if hasAttr(d, "value") {
			choice.value = attrOf(d, "value")
		}
		if hasAttr(d, "disabled") || strings.Contains(attrOf(d, "class"), "placeholder") {
			choice.value = ""
		}
		choices = append(choices, choice)
	}
	return choices
}

// parts gives each field its label and its help, and returns the fields with
// the text that is left between them.
func (w *formWalker) parts() (parts []formPart) {
	var f *formField
	// together is set while the lines read belong to one paragraph.
	var together bool

	for _, late := range w.src.fields {
		if late.id != "" && len(late.choices) == 1 && late.choices[0].label == "" {
			late.choices[0].label = w.labels[late.id]
		}
	}
	for i, ev := range w.events {
		if ev.kind != fieldEvent {
			continue
		}
		f = ev.field
		if f.kind == hiddenField || f.kind == buttonField {
			continue
		}
		if f.label == "" && !f.hasChoices() {
			f.label = w.labels[f.id]
		}
		if f.label == "" {
			f.label = w.before(i, f)
		}
		if f.help == "" && w.texts[f.helpID] != nil && w.texts[f.helpID].isText() {
			f.help = w.take(w.texts[f.helpID])
		}
		w.after(i, f)
	}
	for _, ev := range w.events {
		switch {
		case ev.kind == lineEvent:
			continue
		case ev.kind == fieldEvent && ev.field.kind != droppedField:
			parts = append(parts, formPart{field: ev.field})
		case !ev.isText() || !reWordy.MatchString(stripTags(ev.html)) && !strings.Contains(ev.html, "<img"):
		case together && len(parts) > 0 && ev.tag == "":
			parts[len(parts)-1].text += "<br>" + cleanSpaces(ev.html)
			continue
		default:
			parts = append(parts, formPart{text: cleanSpaces(ev.html), tag: firstText(ev.tag, "p")})
			together = ev.tag == ""
			continue
		}
		together = false
	}
	return parts
}

func (w *formWalker) take(ev *formEvent) string {
	ev.used = true
	return ev.html
}

func (w *formWalker) at(i int) (ev *formEvent) {
	if i >= 0 && i < len(w.events) {
		ev = w.events[i]
	}
	return ev
}

// before is the text before a field that names it, or "".
func (w *formWalker) before(i int, f *formField) (label string) {
	var j int
	var ev, next *formEvent
	var blocks bool
	var plain string

	for j = i - 1; j >= 0 && (w.events[j].kind == lineEvent || w.events[j].kind == blockEvent); j-- {
		blocks = blocks || w.events[j].kind == blockEvent
	}
	ev = w.at(j)
	if ev == nil || !ev.isText() || ev.tag != "" {
		goto end
	}
	next = w.at(j + 1)
	if w.at(j-1) != nil && w.events[j-1].kind == fieldEvent && next.kind != fieldEvent && !ev.label {
		// It is on the same line as the field before it.
		goto end
	}
	plain = cleanSpaces(html.UnescapeString(stripTags(ev.html)))
	if !reWordy.MatchString(plain) {
		goto end
	}
	if blocks && !ev.label && (f.placeholder != "" && !strings.HasSuffix(plain, ":") || len(plain) > maxLabel || strings.HasSuffix(plain, ".")) {
		goto end
	}
	if blocks && !ev.label && f.hasChoices() && len(f.choices) == 1 {
		// A box to tick has its own label.
		goto end
	}
	label = w.take(ev)
end:
	return label
}

// after uses the text that follows a field on its own line, as its label if
// it has none, or as its help.
func (w *formWalker) after(i int, f *formField) {
	var ev, next *formEvent

	ev, next = w.at(i+1), w.at(i+2)
	if ev == nil || !ev.isText() || ev.tag != "" || next != nil && next.kind == fieldEvent {
		return
	}
	if !reWordy.MatchString(stripTags(ev.html)) {
		ev.used = true
		return
	}
	switch {
	case f.kind == droppedField:
		ev.used = true
	case f.label == "" && f.placeholder == "" && f.aria == "" && !f.hasChoices():
		f.label = w.take(ev)
	case f.help == "":
		f.help = w.take(ev)
	}
}

// fieldMark is the stand-in for the nth field of a formSource.
func fieldMark(n int) string {
	return "<" + fieldTag + ` n="` + strconv.Itoa(n) + `"></` + fieldTag + ">"
}

// inlineHTML is the part of some HTML that a label can hold.
func inlineHTML(src string) (out string) {
	var root *xhtml.Node
	var err error

	root, err = xhtml.Parse(strings.NewReader(src))
	if err != nil {
		goto end
	}
	out = cleanSpaces((&formWalker{}).inline(root))
end:
	return out
}

// oneLine is the text of some HTML, on one line.
func oneLine(src string) string {
	return cleanSpaces(decodeEntities(stripTags(inlineHTML(src))))
}
