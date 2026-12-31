package migrate

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/newclarity/valjean/wpsrc"
	xhtml "golang.org/x/net/html"
)

const (
	// maxFormPage is how much of an old page is read to find its forms.
	maxFormPage = 8 << 20
	// formPageTimeout is how long an old page may take.
	formPageTimeout = 30 * time.Second
	otherForms      = "a form plugin"
)

// formShortcodes maps the shortcodes that show a form to their plugins.
var formShortcodes = map[string]string{
	"contact-form-7": contactForm7, "contact-form": jetpackForms,
	"wpforms": "WPForms", "gravityform": "Gravity Forms", "gravityforms": "Gravity Forms",
	"ninja_form": "Ninja Forms", "ninja_forms": "Ninja Forms", "ninja_forms_display_form": "Ninja Forms",
	"fluentform": "Fluent Forms", "formidable": "Formidable Forms", "forminator_form": "Forminator",
	"caldera_form": "Caldera Forms", "ws_form": "WS Form", "everest_form": "Everest Forms", "weforms": "weForms",
	"happyforms": "HappyForms", "quform": "Quform", "si-contact-form": "Fast Secure Contact Form",
}

// formPlugins say how to recognize each plugin's block, and its form in a page
// that WordPress sent.
var formPlugins = []struct {
	name  string
	block string
	marks *regexp.Regexp
}{
	{contactForm7, "contact-form-7", regexp.MustCompile(`wpcf7`)},
	{jetpackForms, "jetpack", regexp.MustCompile(`jetpack-contact-form|contact-form commentsblock|jp-contact-form|grunion`)},
	{"WPForms", "wpforms", regexp.MustCompile(`wpforms`)},
	{"Gravity Forms", "gravityforms", regexp.MustCompile(`gform|gravityform`)},
	{"Ninja Forms", "ninja-forms", regexp.MustCompile(`nf-form|ninja-forms`)},
	{"Fluent Forms", "fluentfom", regexp.MustCompile(`fluent_?form|frm-fluent-form`)},
	{"Formidable Forms", "formidable", regexp.MustCompile(`frm_forms|frm-show-form|frm_`)},
	{"Forminator", "forminator", regexp.MustCompile(`forminator`)},
	{"Caldera Forms", "caldera-forms", regexp.MustCompile(`caldera`)},
	{"WS Form", "wsf-block", regexp.MustCompile(`wsf-form|ws-form`)},
	{"Everest Forms", "everest-forms", regexp.MustCompile(`everest-form|evf-`)},
	{"weForms", "weforms", regexp.MustCompile(`wpuf-form|weforms`)},
	{"HappyForms", "happyforms", regexp.MustCompile(`happyforms`)},
	{"Quform", "quform", regexp.MustCompile(`quform`)},
}

var (
	reSignUp = regexp.MustCompile(`(?i)mailchimp|mc4wp|mailpoet|newsletter|subscri|convertkit|mailerlite`)
	// reAccount is a form that only WordPress can act on.
	reAccount = regexp.MustCompile(`(?i)wp-login\.php|action=(?:register|lostpassword)|wp-comments-post|\bcommentform\b|\bsearch-?form\b|valjean-form|api\.web3forms\.com`)
	reNumber  = regexp.MustCompile(`\d+`)
	// reCF7Unit is how Contact Form 7 marks a form: its ID, the page's, and
	// which one it is on the page.
	reCF7Unit = regexp.MustCompile(`(wpcf7-f\d+)-\S*`)
)

// formPluginOf is the plugin that a block belongs to.
func formPluginOf(block string) (plugin string) {
	plugin = otherForms + " (block " + block + ")"
	for _, one := range formPlugins {
		if strings.HasPrefix(block, one.block+"/") {
			plugin = one.name
			break
		}
	}
	if reSignUp.MatchString(block) {
		plugin = "block " + block
	}
	return plugin
}

// shortcodeFormID is the ID a shortcode has for its form.
func shortcodeFormID(sc shortcode) (id string) {
	var a map[string]string
	var values []string

	a, values = parseAttributes(sc.attrs)
	for _, key := range []string{"id", "form_id", "formid", "form", "key"} {
		id = firstText(id, a[key])
	}
	if id == "" && len(values) > 0 {
		id = values[0]
	}
	return id
}

// readShortcodeForm reads the form that a shortcode shows from the site's
// sources, or returns nil when they don't hold its fields.
func readShortcodeForm(site *wpsrc.Site, sc shortcode) (f *Form) {
	switch {
	case isCF7(site, sc):
		f = readCF7Form(site, findCF7Form(site, sc))
	case formShortcodes[sc.name] == jetpackForms:
		f = readJetpackShortcode(site, sc)
	}
	return f
}

// isCF7 reports whether a shortcode is one of Contact Form 7's. Its first
// versions had the name that Jetpack uses, with a number after it.
func isCF7(site *wpsrc.Site, sc shortcode) bool {
	return sc.name == "contact-form-7" || sc.name == "contact-form" && atoi(shortcodeFormID(sc)) > 0 && findCF7Form(site, sc) != nil
}

// placeShortcodeForm shows the form of one of formShortcodes.
func (c *converter) placeShortcodeForm(sc shortcode) (text string, keep func()) {
	var site *wpsrc.Site
	var plugin, id, key string
	var post *wpsrc.Post

	site = c.entry.site.Source.Site
	plugin, id = formShortcodes[sc.name], shortcodeFormID(sc)
	key = plugin + " " + id
	switch {
	case isCF7(site, sc):
		plugin = contactForm7
		post = findCF7Form(site, sc)
		if post != nil {
			id = strconv.Itoa(post.ID)
		}
		key = plugin + " " + id
	case plugin == jetpackForms:
		key = "jetpack " + sc.source
	}
	return c.placeForm(key, func() (f *Form) {
		f = readShortcodeForm(site, sc)
		if f == nil {
			f = c.readPageForm(plugin, id)
		}
		return f
	})
}

// placeOldForm shows the form of a plugin whose fields the sources don't hold,
// read from the old site's page.
func (c *converter) placeOldForm(plugin, id string) (text string, keep func()) {
	var key string

	key = plugin + " " + id
	if id == "" {
		key += " on " + c.entry.path
	}
	return c.placeForm(key, func() *Form { return c.readPageForm(plugin, id) })
}

// readPageForm reads a form from the page of the old site that shows it.
func (c *converter) readPageForm(plugin, id string) (f *Form) {
	var post *wpsrc.Post
	var doc, form *xhtml.Node
	var path, reason string

	f = &Form{Plugin: plugin}
	post = c.entry.site.Source.Site.Posts[atoi(id)]
	if post != nil && strings.Contains(post.Type, "form") {
		f.Title = pageTitle(post)
	}
	if reSignUp.MatchString(plugin) {
		f.LeftOut = "it signs visitors up for a mailing list"
		goto end
	}
	path = c.entry.wpPath
	if c.entry.home || c.entry.post.ID == 0 {
		// A sidebar has no page of its own.
		path = "/"
	}
	doc, reason = c.planner.oldPage(c.entry.site, path)
	if doc == nil {
		f.LeftOut = noFormInSources + ", and " + reason
		goto end
	}
	form, reason = findPageForm(doc, plugin, id)
	if form == nil {
		f.LeftOut = noFormInSources + ", and " + reason
		goto end
	}
	f.parts, f.unsupported = readFormNode(form, formSource{page: true})
end:
	return f
}

// oldPage reads a page of the old site, once. reason says why there is none.
func (p *planner) oldPage(sp *SitePlan, path string) (doc *xhtml.Node, reason string) {
	var link, domain string
	var ok bool
	var page oldPage

	domain = sp.Spec.Domains[0]
	link = "https://" + domain + path
	page, ok = p.oldPages[link]
	if ok {
		goto end
	}
	switch {
	case !p.plan.Settings.Download:
		page.reason = "downloads from the old site are off"
	case p.gone[domain] != "":
		page.reason = p.gone[domain]
	default:
		page = p.fetchPage(domain, link)
	}
	p.oldPages[link] = page
end:
	return page.doc, page.reason
}

// oldPage is a page of the old site, or why it can't be read.
type oldPage struct {
	doc    *xhtml.Node
	reason string
}

func (p *planner) fetchPage(domain, link string) (page oldPage) {
	var ctx context.Context
	var cancel context.CancelFunc
	var client *http.Client
	var req *http.Request
	var resp *http.Response
	var urlErr *url.Error
	var err error

	ctx, cancel = context.WithTimeout(p.ctx, formPageTimeout)
	defer cancel()
	client = p.httpClient
	if client == nil {
		client = &http.Client{}
	}
	if p.pagesRead > 0 && p.plan.Settings.Throttle > 0 {
		err = sleep(ctx, p.plan.Settings.Throttle)
		if err != nil {
			page.reason = "reading the old page stopped: " + err.Error()
			goto end
		}
	}
	p.pagesRead++
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		page.reason = "the old page has an address that can't be read: " + err.Error()
		goto end
	}
	req.Header.Set("User-Agent", p.plan.Settings.UserAgent)
	resp, err = client.Do(req)
	if errors.As(err, &urlErr) {
		// Its address is in the reason already.
		err = urlErr.Err
	}
	if err != nil {
		page.reason = "the old site " + domain + " can't be reached (" + err.Error() + ")"
		p.gone[domain] = page.reason
		goto end
	}
	defer closeBody(resp)
	switch {
	case resp.StatusCode != http.StatusOK:
		page.reason = "the old page " + link + " answers HTTP " + strconv.Itoa(resp.StatusCode)
	case pathKey(resp.Request.URL.Path) != pathKey(req.URL.Path):
		page.reason = "the old page " + link + " leads to " + resp.Request.URL.String()
	default:
		page.doc, err = xhtml.Parse(io.LimitReader(resp.Body, maxFormPage))
		if err != nil {
			page.reason = "the old page " + link + " can't be read (" + err.Error() + ")"
			page.doc = nil
		}
	}
end:
	return page
}

// formMarks is what a form and the two elements around it say about it.
func formMarks(n *xhtml.Node) string {
	var b strings.Builder

	b.WriteString(attrOf(n, "action") + "\n")
	for i := 0; n != nil && i < 3; i, n = i+1, n.Parent {
		if n.Data == "body" {
			break
		}
		for _, a := range n.Attr {
			if a.Key == "id" || a.Key == "class" || strings.HasPrefix(a.Key, "data-form") {
				b.WriteString(a.Val + "\n")
			}
		}
	}
	return b.String()
}

// findPageForm finds a plugin's form in a page: the one with its ID, or the
// only one there could be.
func findPageForm(doc *xhtml.Node, plugin, id string) (form *xhtml.Node, reason string) {
	var all, own []*xhtml.Node
	var marks *regexp.Regexp
	var text, ids string
	var seen bool

	for _, one := range formPlugins {
		if one.name == plugin {
			marks = one.marks
		}
	}
	for n := range doc.Descendants() {
		if n.Type != xhtml.ElementNode {
			continue
		}
		seen = seen || marks != nil && marks.MatchString(attrOf(n, "class")+" "+attrOf(n, "id"))
		if n.Data != "form" || !isContactForm(n) {
			continue
		}
		all = append(all, n)
		text = formMarks(n)
		_, ids, _ = strings.Cut(text, "\n")
		ids = reCF7Unit.ReplaceAllString(ids, "$1")
		if marks == nil || !marks.MatchString(text) {
			continue
		}
		own = append(own, n)
		if form == nil && id != "" && slices.Contains(reNumber.FindAllString(ids, -1), id) {
			form = n
		}
	}
	switch {
	case form != nil:
	case len(own) == 1:
		form = own[0]
	case len(own) == 0 && len(all) == 1 && marks == nil:
		form = all[0]
	case len(own) > 1:
		reason = "the old page has several forms, so Valjean can't tell which it is"
	case seen:
		reason = "the old page builds it with JavaScript"
	default:
		reason = "the old page doesn't show it"
	}
	return form, reason
}

// isContactForm reports whether a form of a page may be one that sends a
// message, rather than one that searches, comments or signs in.
func isContactForm(n *xhtml.Node) (ok bool) {
	ok = !strings.EqualFold(attrOf(n, "method"), "get") && attrOf(n, "role") != "search" && !reAccount.MatchString(formMarks(n))
	for _, one := range controls(n) {
		if attrOf(one, "name") == "s" {
			ok = false
		}
	}
	return ok
}
