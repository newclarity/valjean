package migrate

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/wpsrc"
)

// oldPages are the pages of the old site a test has, by path, and
// formsOfTestSite its site file's forms: part. With no pages the site is gone.
var (
	oldPages        map[string]string
	formsOfTestSite sitespec.Forms
	oldSite         = &http.Client{Transport: oldSiteTransport{}}
)

type oldSiteTransport struct{}

func (oldSiteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if oldPages == nil {
		return nil, errors.New("no such host")
	}
	text, ok := oldPages[req.URL.Path]
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(text)), Header: http.Header{}, Request: req}
	if !ok {
		resp.StatusCode = http.StatusNotFound
	}
	return resp, nil
}

func testSettings() Settings {
	s := DefaultSettings()
	s.Throttle = 0
	return s
}

func withForms(t *testing.T, pages map[string]string, forms sitespec.Forms) {
	t.Helper()
	oldPages, formsOfTestSite = pages, forms
	t.Cleanup(func() { oldPages, formsOfTestSite = nil, sitespec.Forms{} })
}

const testKey = "11111111-aaaa-bbbb"

// cf7Post is a Contact Form 7 form; settings are pairs for its mail.
func cf7Post(id int, title string) corePost {
	return corePost{id: id, typ: contactForm7Type, name: slugOf(title), title: title}
}

func cf7Meta(id, metaID int, key string, value string) string {
	return "INSERT INTO wp_postmeta VALUES (" + strings.Join([]string{number3(metaID), number3(id), sqlText(key), sqlText(value)}, ",") + ");"
}

func number3(n int) string { return (&block{attrs: map[string]any{"n": float64(n)}}).count("n", 0) }

func TestContactForm7(t *testing.T) {
	const template = `<label> Your name
    [text* your-name autocomplete:name] </label>

<label> Your email
    [email* your-email autocomplete:email] </label>

Phone (optional)
[tel phone 40/20 placeholder "555 0100"] <br>
<h2>About you</h2>
<p>Pick what you <b>like</b> best.
We read it all.</p>
<label>Topic [select* topic include_blank default:2 "Sales|sales@b.test" "Help & support"]</label>
Colors: [checkbox colors use_label_element "Red" "Blue"]
[radio size default:1 "Small" "Large"]
Visit [date visit min:2026-01-01 max:today] (we are closed on Sunday)
Your subject [text subject]
[quiz sum "1+1=?|2"]
<label> Your message (optional)
    [textarea your-message x5] </label>
[acceptance terms] I agree to the <a href="https://b.test/terms/" onclick="x()">terms</a> {{yes}}. [/acceptance]
[hidden source "website"]
[response]
[submit "Send it"]`
	withForms(t, nil, sitespec.Forms{Key: testKey})
	plan := buildCorePlan(t, ",(3,'admin_email','boss@b.test','yes'),(4,'blogname','B &amp; Co','yes')", []corePost{
		{id: 1, typ: "page", name: "contact", title: "Contact", content: "Hi.\n\n[contact-form-7 id=\"abc1234\" title=\"Old\"]\n\nBye."},
		{id: 2, typ: "page", name: "more", title: "More", content: `<!-- wp:contact-form-7/contact-form-selector {"id":9,"hash":"abc1234"} --><div class="x">[contact-form-7 id="9"]</div><!-- /wp:contact-form-7/contact-form-selector -->`},
		{id: 3, typ: "page", name: "terms", title: "Terms"},
		cf7Post(9, "Contact form 1"),
	}, cf7Meta(9, 100, "_form", template), cf7Meta(9, 101, "_hash", "abc1234def"),
		cf7Meta(9, 102, "_mail", phpText([]any{"subject", `[_site_title] "[your-subject]"`, "recipient", "[_site_admin_email]", "additional_headers", "Reply-To: [your-email]\nCc: two@b.test"})),
		cf7Meta(9, 103, "_messages", phpText([]any{"mail_sent_ok", `Thanks, "friend".`})),
		cf7Meta(9, 104, "_mail_2", phpText([]any{"active", true})))
	want := "Hi.\n\n{{< valjean/form \"contact\" `Thanks, \"friend\".` >}}\n" + `<label>Your name <input name="name" autocomplete="name" required></label>
<label>Your email <input type="email" name="email" autocomplete="email" required></label>
<label>Phone (optional) <input type="tel" name="phone" maxlength="20" placeholder="555 0100"></label>
<h2>About you</h2>
<p>Pick what you <b>like</b> best.<br>We read it all.</p>
<label>Topic <select name="topic" required>
<option value="">—Please choose an option—</option>
<option>Sales</option>
<option selected>Help &amp; support</option>
</select></label>
<fieldset>
<legend>Colors:</legend>
<label><input type="checkbox" name="colors" value="Red"> Red</label>
<label><input type="checkbox" name="colors" value="Blue"> Blue</label>
</fieldset>
<fieldset>
<legend>Size</legend>
<label><input type="radio" name="size" value="Small" checked required> Small</label>
<label><input type="radio" name="size" value="Large"> Large</label>
</fieldset>
<label>Visit <input type="date" name="visit" min="2026-01-01"> <small>(we are closed on Sunday)</small></label>
<label>Your subject <input name="subject"></label>
<label>Your message (optional) <textarea name="message"></textarea></label>
<label><input type="checkbox" name="terms" value="Yes" required> I agree to the <a href="/terms/">terms</a> &#123;&#123;yes}}.</label>
<input type="hidden" name="source" value="website">
<button>Send it</button>
{{< /valjean/form >}}` + "\n\nBye."
	if got := pageByID(t, plan, 1).Body; got != want {
		t.Errorf("page = \n%s\nwant\n%s", got, want)
	}
	if len(plan.Forms) != 1 {
		t.Fatalf("forms = %+v", plan.Forms)
	}
	f := plan.Forms[0]
	if f.Name != "contact" || strings.Join(f.Pages, " ") != "/contact/ /more/" || strings.Join(f.To, " ") != "boss@b.test two@b.test" || len(f.Notes) != 2 {
		t.Errorf("form = %+v", f)
	}
	if shortcodeNames(plan) != "" || len(plan.DroppedBlocks) > 0 {
		t.Errorf("still reported: %q %v", shortcodeNames(plan), plan.DroppedBlocks)
	}
}

func TestContactForm7LeftOut(t *testing.T) {
	for template, want := range map[string]string{
		`[file resume limit:1mb]`:            "a file upload",
		`[text a] [group g]x[/group]`:        "the tag [group], from another plugin",
		`[text a]<script>x()</script>`:       "a script",
		`[hidden p default:get]`:             "a hidden field that WordPress fills in",
		`[submit "Go"]`:                      "no fields",
		`[text a] <input type="file">`:       "a file upload",
		`[select where data:countries]`:      "a list that WordPress fills in",
		`<div style="display:none">[text a]`: "depends on another answer",
	} {
		plan := buildCorePlan(t, "", []corePost{
			{id: 1, typ: "page", name: "p", title: "P", content: "One\n\n[contact-form-7 id=\"9\"]\n\nTwo"}, cf7Post(9, "Job form"),
		}, cf7Meta(9, 100, "_form", template))
		if body := pageByID(t, plan, 1).Body; body != "One\n\nTwo" {
			t.Errorf("%s: page = %q", template, body)
		}
		if !strings.Contains(problems(plan), "the form job-form (Contact Form 7) is left out of /p/") || !strings.Contains(problems(plan), want) {
			t.Errorf("%s: no %q in:\n%s", template, want, problems(plan))
		}
	}
	plan := buildCorePlan(t, "", []corePost{
		{id: 1, typ: "page", name: "p", title: "P", content: `[contact-form-7 id="9"]`}, cf7Post(9, "Job form"),
	}, cf7Meta(9, 100, "_form", "[text a][select to]"), cf7Meta(9, 101, "_mail", phpText([]any{"recipient", "[to]"})))
	if !strings.Contains(problems(plan), "an address that depends on an answer") {
		t.Errorf("problems:\n%s", problems(plan))
	}
}

func TestJetpackForms(t *testing.T) {
	const src = `<!-- wp:jetpack/contact-form {"to":"a@b.test","customThankyou":"message","customThankyouMessage":"Got <b>it</b>."} --><div class="wp-block-jetpack-contact-form">
<!-- wp:heading {"level":3} --><h3 class="wp-block-heading">Write us</h3><!-- /wp:heading -->
<!-- wp:jetpack/field-name {"required":true} --><div><!-- wp:jetpack/label {"label":"Name"} /--><!-- wp:jetpack/input /--></div><!-- /wp:jetpack/field-name -->
<!-- wp:jetpack/field-email {"required":true,"requiredText":"*"} /-->
<!-- wp:jetpack/field-select {"label":"Topic","options":["One","Two"]} /-->
<!-- wp:jetpack/field-checkbox-multiple {"label":"Days"} --><div><!-- wp:jetpack/options --><ul><!-- wp:jetpack/option {"label":"Mon"} /--><!-- wp:jetpack/option {"label":"Tue"} /--></ul><!-- /wp:jetpack/options --></div><!-- /wp:jetpack/field-checkbox-multiple -->
<!-- wp:jetpack/field-checkbox {"label":"Call me"} /-->
<!-- wp:jetpack/field-consent /-->
<!-- wp:jetpack/field-textarea {"label":"Message"} /-->
<!-- wp:jetpack/button {"element":"button","text":"Contact Us"} /--></div><!-- /wp:jetpack/contact-form -->`
	withForms(t, nil, sitespec.Forms{})
	plan := buildCorePlan(t, ",(3,'blogname','Kentwood','yes')", []corePost{
		{id: 1, typ: "page", name: "contact", title: "Contact", content: src},
		{id: 2, typ: "page", name: "old", title: "Old", content: `[contact-form to="b@b.test" subject="Hi %26 bye"][contact-field label="Color" type="radio" options="Red,Green&#x002c; dark" required="1" /][contact-field label="Site" type="url"/][/contact-form]`},
		{id: 3, typ: "page", name: "empty", title: "Empty", content: `[contact-form][/contact-form]`},
		{id: 4, typ: "page", name: "synced", title: "Synced", content: `<!-- wp:jetpack/contact-form {"ref":5} /-->`},
		{id: 5, typ: jetpackFormType, name: "quote", title: "Ask for a quote", content: `<!-- wp:jetpack/contact-form {"customThankyou":"redirect","customThankyouRedirect":"http://b.test/old/"} --><div><!-- wp:jetpack/field-text {"label":"What?"} /--></div><!-- /wp:jetpack/contact-form -->`},
		{id: 6, typ: "page", name: "cv", title: "CV", content: `<!-- wp:jetpack/contact-form --><div><!-- wp:jetpack/field-text /--><!-- wp:jetpack/field-file /--><!-- wp:jetpack/field-text {"conditionalLogic":{"enabled":true}} /--></div><!-- /wp:jetpack/contact-form -->`},
	})
	want := `{{< valjean/form "contact" "Got it." >}}
<h3>Write us</h3>
<label>Name (required) <input name="name" required></label>
<label>Email * <input type="email" name="email" required></label>
<label>Topic <select name="topic">
<option value="">Select an option</option>
<option>One</option>
<option>Two</option>
</select></label>
<fieldset>
<legend>Days</legend>
<label><input type="checkbox" name="days" value="Mon"> Mon</label>
<label><input type="checkbox" name="days" value="Tue"> Tue</label>
</fieldset>
<label><input type="checkbox" name="call-me" value="Yes"> Call me</label>
<p>By submitting your information, you&#39;re giving us permission to email you. You may unsubscribe at any time.</p>
<input type="hidden" name="consent" value="Yes">
<label>Message <textarea name="message"></textarea></label>
<button>Contact Us</button>
<input type="hidden" name="subject" value="[Kentwood] Contact">
{{< /valjean/form >}}`
	if got := pageByID(t, plan, 1).Body; got != want {
		t.Errorf("page = \n%s\nwant\n%s", got, want)
	}
	for id, wants := range map[int][]string{
		2: {`<legend>Color (required)</legend>`, `value="Green, dark"> Green, dark</label>`, `type="url" name="site"`, `value="Hi &amp; bye"`, "<button>Send</button>"},
		3: {`<label>Name (required) <input name="name" required>`, `type="email" name="email" required`, `type="url" name="website"`, `<textarea name="message">`},
		4: {`{{< valjean/form "ask-for-a-quote" "/old/" >}}`, `<label>What? <input name="what"></label>`, `[Kentwood] Synced`},
		6: {},
	} {
		body := pageByID(t, plan, id).Body
		for _, one := range wants {
			if !strings.Contains(body, one) {
				t.Errorf("no %q in:\n%s", one, body)
			}
		}
	}
	if !strings.Contains(problems(plan), "the form cv (Jetpack) is left out of /cv/: it has a file upload, a field that depends on another answer;") {
		t.Errorf("problems:\n%s", problems(plan))
	}
	if !strings.Contains(problems(plan), "went to different addresses, and one key e-mails one address: contact (a@b.test), old (b@b.test)") {
		t.Errorf("problems:\n%s", problems(plan))
	}
	if plan.HugoForms.Action != PermalinksOff {
		t.Errorf("without a key, action = %s", plan.HugoForms.Action)
	}
}

func TestFormSettings(t *testing.T) {
	withForms(t, nil, sitespec.Forms{Key: testKey, Each: map[string]*sitespec.FormSetting{
		"quote": {Key: "22222222-cccc"}, "old": sitespec.DropForm(), "nope": {},
	}})
	form := func(name string) string {
		return `<!-- wp:jetpack/contact-form {"formTitle":"` + name + `"} --><!-- wp:jetpack/field-email /--><!-- /wp:jetpack/contact-form -->`
	}
	plan := buildCorePlan(t, "", []corePost{
		{id: 1, typ: "page", name: "a", title: "A", content: form("Quote")},
		{id: 2, typ: "page", name: "b", title: "B", content: form("Old")},
		{id: 3, typ: "page", name: "c", title: "C", content: form("")},
	})
	if body := pageByID(t, plan, 2).Body; body != "" {
		t.Errorf("a dropped form is in the page:\n%s", body)
	}
	if !strings.Contains(problems(plan), "lists forms that no page shows: nope; the pages show: quote, old, c") {
		t.Errorf("problems:\n%s", problems(plan))
	}
	const toml = "# Added by valjean: the Web3Forms keys of your contact forms.\n[params.valjean.forms]\n  key = \"11111111-aaaa-bbbb\"\n  [params.valjean.forms.keys]\n    quote = \"22222222-cccc\"\n"
	if got := plan.HugoForms.Block(); got != toml {
		t.Errorf("block =\n%s", got)
	}
	for config, want := range map[string]PermalinksAction{
		"hugo.toml\n[params]\nx = 1\n": PermalinksAppend, "hugo.toml\nparams = {x = 1}\n": PermalinksManual,
		"hugo.toml\n" + toml: PermalinksPresent, "hugo.toml\n" + strings.Replace(toml, "1", "3", 1): PermalinksManual,
		"hugo.toml\n[params.valjean]\n": PermalinksManual, "hugo.yaml\ntitle: x\n": PermalinksAppend, "hugo.yaml\nparams:\n  x: 1\n": PermalinksManual,
	} {
		name, text, _ := strings.Cut(config, "\n")
		plan := buildCorePlan(t, "", []corePost{{id: 1, typ: "page", name: "a", title: "A", content: form("Quote")}})
		path := filepath.Join(string(plan.SiteDir), name)
		err := os.WriteFile(path, []byte(text), 0o644)
		if err != nil {
			t.Fatal(err)
		}
		p := &planner{plan: plan}
		plan.Problems = nil
		err = p.planForms()
		if err != nil || plan.HugoForms.Action != want {
			t.Errorf("%s: action = %s (%s), err %v, want %s", config, plan.HugoForms.Action, plan.HugoForms.Reason, err, want)
		}
		if want != PermalinksAppend {
			continue
		}
		result, err := plan.Write(WriteArgs{Context: t.Context()})
		data, _ := os.ReadFile(path)
		if err != nil || !result.FormsAdded || !strings.Contains(string(data), "22222222-cccc") {
			t.Errorf("%s: config after convert (err %v):\n%s", config, err, data)
		}
		if !strings.Contains(strings.Join(result.Files, " "), "layouts/shortcodes/valjean/form.html") {
			t.Errorf("no shortcode among %v", result.Files)
		}
	}
}

const wpformsPage = `<!DOCTYPE html><html><head><style>x</style></head><body>
<form role="search" method="get"><input name="s"></form>
<div class="wpforms-container" id="wpforms-12"><form id="wpforms-form-12" class="wpforms-validate wpforms-form" data-formid="12" method="post" action="/contact/">
<noscript class="wpforms-error-noscript">Please enable JavaScript</noscript>
<div class="wpforms-field-container">
<div id="wpforms-12-field_0-container" class="wpforms-field wpforms-field-name"><fieldset><legend class="wpforms-field-label">Name <span class="wpforms-required-label" aria-hidden="true">*</span></legend>
<div class="wpforms-field-row"><div><input type="text" id="wpforms-12-field_0" name="wpforms[fields][0][first]" required><label for="wpforms-12-field_0" class="wpforms-field-sublabel after">First</label></div>
<div><input type="text" id="wpforms-12-field_0-last" name="wpforms[fields][0][last]" required><label for="wpforms-12-field_0-last">Last</label></div></div></fieldset></div>
<div class="wpforms-field"><label for="wpforms-12-field_1">Email</label><input type="email" id="wpforms-12-field_1" name="wpforms[fields][1]" required></div>
<div class="wpforms-field"><fieldset><legend>Which?</legend><ul>
<li><input type="radio" id="r1" name="wpforms[fields][3]" value="A"><label for="r1">Choice A</label></li>
<li><input type="radio" id="r2" name="wpforms[fields][3]" value="B" checked><label for="r2">Choice B</label></li></ul></fieldset></div>
<div class="wpforms-field"><label for="m">Comment</label><textarea id="m" name="wpforms[fields][2]" aria-describedby="d"></textarea><div id="d" class="wpforms-field-description">Be kind.</div></div>
</div>
<div class="wpforms-field wpforms-field-hp"><label for="hp">Website</label><input type="text" name="wpforms[hp]" id="hp"></div>
<div class="wpforms-recaptcha-container"><div class="g-recaptcha"></div><input type="text" name="g-recaptcha-hidden" style="position:absolute"></div>
<div class="wpforms-submit-container"><input type="hidden" name="wpforms[id]" value="12"><button type="submit" name="wpforms[submit]">Submit</button><img src="data:x" style="display: none;"></div>
</form></div></body></html>`

func TestFormFromOldPage(t *testing.T) {
	withForms(t, map[string]string{
		"/contact/": wpformsPage, "/two/": wpformsPage + wpformsPage, "/js/": `<div id="nf-form-3-cont" class="nf-form-cont"></div>`,
		"/upload/": strings.Replace(wpformsPage, `<textarea id="m"`, `<input type="file"><textarea id="m"`, 1),
		"/logic/":  strings.Replace(wpformsPage, `class="wpforms-field"`, `class="wpforms-field wpforms-conditional-field"`, 1),
		"/own/":    `<form class="valjean-form" method="post"><input name="a"></form>`,
	}, sitespec.Forms{Key: testKey})
	content := `Hi [wpforms id="12"] there`
	plan := buildCorePlan(t, "", []corePost{
		{id: 1, typ: "page", name: "contact", title: "Contact", content: `<!-- wp:wpforms/form-selector {"formId":"12"} /-->`},
		{id: 2, typ: "page", name: "two", title: "Two", content: `[wpforms id="12"]`},
		{id: 3, typ: "page", name: "gone", title: "Gone", content: strings.ReplaceAll(content, "12", "13")},
		{id: 4, typ: "page", name: "js", title: "JS", content: `[ninja_form id=3]`},
		{id: 5, typ: "page", name: "upload", title: "Upload", content: `[wpforms id="14"]`},
		{id: 6, typ: "page", name: "logic", title: "Logic", content: `[wpforms id="15"]`},
		{id: 7, typ: "page", name: "own", title: "Own", content: `[gravityform id="1"]`},
		{id: 8, typ: "page", name: "news", title: "News", content: `<!-- wp:mailchimp-for-wp/form /-->`},
		{id: 12, typ: "wpforms", name: "write", title: "Write to us"},
	})
	want := `{{< valjean/form "write-to-us" >}}
<p>Name</p>
<label>First <input name="first" required></label>
<label>Last <input name="last" required></label>
<label>Email <input type="email" name="email" required></label>
<fieldset>
<legend>Which?</legend>
<label><input type="radio" name="which" value="A"> Choice A</label>
<label><input type="radio" name="which" value="B" checked> Choice B</label>
</fieldset>
<label>Comment <textarea name="message"></textarea> <small>Be kind.</small></label>
<button>Submit</button>
{{< /valjean/form >}}`
	got := strings.Replace(pageByID(t, plan, 1).Body, "<p>Name *</p>", "<p>Name</p>", 1)
	if got != want {
		t.Errorf("page = \n%s\nwant\n%s", got, want)
	}
	if body := pageByID(t, plan, 2).Body; !strings.Contains(body, `valjean/form "write-to-us"`) {
		t.Errorf("the second page lacks the form:\n%s", body)
	}
	if body := pageByID(t, plan, 3).Body; body != "Hi  there" && body != "Hi there" {
		t.Errorf("page 3 = %q", body)
	}
	for _, one := range []string{
		"gone (WPForms) is left out of /gone/: your export doesn't have its fields, and the old page https://b.test/gone/ answers HTTP 404",
		"js (Ninja Forms) is left out of /js/: your export doesn't have its fields, and the old page builds it with JavaScript",
		"upload (WPForms) is left out of /upload/: it has a file upload",
		"logic (WPForms) is left out of /logic/: it has a field that depends on another answer",
		"own (Gravity Forms) is left out of /own/: your export doesn't have its fields, and the old page doesn't show it",
		"it signs visitors up for a mailing list",
	} {
		if !strings.Contains(problems(plan), one) {
			t.Errorf("no %q in:\n%s", one, problems(plan))
		}
	}
	oldPages = nil
	plan = buildCorePlan(t, "", []corePost{{id: 1, typ: "page", name: "contact", title: "Contact", content: content}})
	if !strings.Contains(problems(plan), "the old site b.test can't be reached (no such host)") {
		t.Errorf("problems:\n%s", problems(plan))
	}
}

func TestSiteHasForm(t *testing.T) {
	site := wpsrc.NewSite()
	for content, want := range map[string]bool{
		"":                              false,
		"Our contact-form":              false,
		`[wpforms id="1"]`:              true,
		`[contact-form][/contact-form]`: true,
		`<!-- wp:jetpack/contact-form --><!-- wp:jetpack/field-file /--><!-- /wp:jetpack/contact-form -->`: false,
		`<!-- wp:gravityforms/form {"formId":"1"} /-->`:                                                    true,
		`<!-- wp:kadence/form --><form></form><!-- /wp:kadence/form -->`:                                   false,
		`<!-- wp:mailchimp-for-wp/form /-->`:                                                               false,
	} {
		if got := siteHasForm(site, content); got != want {
			t.Errorf("siteHasForm(%q) = %t", content, got)
		}
	}
}

// TestOldPagePlugins reads forms written as each plugin sends them.
func TestOldPagePlugins(t *testing.T) {
	for _, tt := range []struct{ name, shortcode, page, want string }{
		{"gravity", `[gravityform id="1" title="false"]`, `<div class='gform_wrapper gravity-theme' id='gform_wrapper_1' style='display:none'><form method='post' enctype='multipart/form-data' id='gform_1' action='/p/'>
<div class='gform_heading'><p class='gform_required_legend'>&quot;<span class='gfield_required'>*</span>&quot; indicates required fields</p></div>
<div class='gform_body'><div id='gform_fields_1' class='gform_fields'>
<div id="field_1_5" class="gfield gform_validation_container"><label for='input_1_5'>Comments</label><div class='ginput_container'><input name='input_5' id='input_1_5' type='text' value=''/></div><div class='gfield_description'>This field is for validation purposes.</div></div>
<fieldset id="field_1_1" class="gfield"><legend class='gfield_label'>Pick</legend><div class='ginput_container'><div class='gfield_checkbox' id='input_1_1'><div class='gchoice'><input name='input_1.1' type='checkbox' value='A' id='choice_1'/><label for='choice_1'>A one</label></div><div class='gchoice'><input name='input_1.2' type='checkbox' value='B' id='choice_2'/><label for='choice_2'>B</label></div></div></div></fieldset>
<div class="gfield"><label for='input_1_3'>Day<span class="gfield_required">*</span></label><div><input name='input_3' id='input_1_3' type='text' class='datepicker' placeholder='mm/dd/yyyy' aria-describedby="f" aria-required="true"/><span id='f' class='screen-reader-text'>MM slash DD</span></div></div>
<input type='hidden' name='input_7' value='web'/></div></div>
<div class='gform_footer'><input type='submit' value='Submit'/><input type='hidden' name='is_submit_1' value='1' /><script>x()</script></div></form></div>`,
			`<p>&#34;*&#34; indicates required fields</p>
<fieldset>
<legend>Pick</legend>
<label><input type="checkbox" name="pick" value="A"> A one</label>
<label><input type="checkbox" name="pick" value="B"> B</label>
</fieldset>
<label>Day* <input type="date" name="day" required></label>
<input type="hidden" name="hidden" value="web">
<button>Submit</button>`},
		{"cf7", `[contact-form-7 id="12"]`, `<div class="wpcf7 no-js" id="wpcf7-f13-p12-o1"><form class="wpcf7-form" method="post"><input name="wrong"></form></div>
<div class="wpcf7 no-js" id="wpcf7-f12-p1-o2"><div class="screen-reader-response"><p></p><ul></ul></div><form action="/p/#wpcf7-f12-p1-o2" method="post" class="wpcf7-form init"><div style="display: none;"><input type="hidden" name="_wpcf7" value="12" /></div>
<p><label> Your name<br /><span class="wpcf7-form-control-wrap" data-name="your-name"><input size="40" aria-required="true" value="" type="text" name="your-name" /></span> </label></p>
<p>Colors<br /><span class="wpcf7-form-control-wrap"><span class="wpcf7-form-control wpcf7-checkbox"><span class="wpcf7-list-item first"><input type="checkbox" name="colors[]" value="Red" /><span class="wpcf7-list-item-label">Red</span></span><span class="wpcf7-list-item last"><input type="checkbox" name="colors[]" value="Blue" /><span class="wpcf7-list-item-label">Blue</span></span></span></span></p>
<p><span class="wpcf7-form-control wpcf7-acceptance"><span class="wpcf7-list-item"><label><input type="checkbox" name="terms" value="1" /><span class="wpcf7-list-item-label">I agree</span></label></span></span></p>
<p><input class="wpcf7-submit has-spinner" type="submit" value="Send" /></p><div class="wpcf7-response-output" aria-hidden="true"></div></form></div>`,
			`<label>Your name <input name="name" required></label>
<fieldset>
<legend>Colors</legend>
<label><input type="checkbox" name="colors" value="Red"> Red</label>
<label><input type="checkbox" name="colors" value="Blue"> Blue</label>
</fieldset>
<label><input type="checkbox" name="terms" value="1"> I agree</label>
<button>Send</button>`},
		{"fluent", `[fluentform id="3"]`, `<div class='fluentform'><form data-form_id="3" id="fluentform_3" class="frm-fluent-form" method="POST"><fieldset style="border: none!important;"><legend class="ff_screen_reader_title" style="display: block; height: 0!important;text-indent: -999999px;">Contact</legend>
<div style="display: none!important; position: absolute!important;" class="ff-el-group ff-hpsf-container"><div><label for="ff_3_item_sf">Contact</label></div><div><input type="text" name="item_3__fluent_sf" id="ff_3_item_sf"></div></div>
<div class='ff-el-group'><div class="ff-el-input--label"><label for='ff_3_email' aria-label="Email">Email</label></div><div><input type="email" name="email" id="ff_3_email" placeholder="Email Address" data-name="email"></div></div>
<div class='ff-el-group'><div><label for='ff_3_d'>Country</label></div><div><select name="dropdown" id="ff_3_d"><option value="">- Select -</option><option value="us">USA</option></select></div></div>
<div class='ff-el-group'><button type="submit">Submit Form</button></div></fieldset></form></div>`,
			`<label>Email <input type="email" name="email" placeholder="Email Address"></label>
<label>Country <select name="dropdown">
<option value="">- Select -</option>
<option value="us">USA</option>
</select></label>
<button>Submit Form</button>`},
		{"robots", `[wpforms id="7"]`, `<form id="wpforms-form-7" class="wpforms-form" data-formid="7" method="post">
<div class="wpforms-field"><label for="a">Phone</label><input type="text" id="a" name="wpforms[fields][5]" tabindex="-1" aria-hidden="true"></div>
<div class="wpforms-field"><label for="b" class="wpforms-label-hide">Your e-mail</label><input type="email" id="b" name="wpforms[fields][1]" placeholder="E-mail"></div>
<label class="forminator-hidden" aria-hidden="true">Please do not fill in this field.<input type="text" name="input_7"></label>
<button type="submit">Go</button></form>`,
			`<label>Your e-mail <input type="email" name="email" placeholder="E-mail"></label>
<button>Go</button>`},
	} {
		withForms(t, map[string]string{"/p/": "<html><body>" + tt.page + "</body></html>"}, sitespec.Forms{Key: testKey})
		plan := buildCorePlan(t, "", []corePost{{id: 1, typ: "page", name: "p", title: "P", content: tt.shortcode}})
		want := "{{< valjean/form \"p\" >}}\n" + tt.want + "\n{{< /valjean/form >}}"
		if got := pageByID(t, plan, 1).Body; got != want {
			t.Errorf("%s: page = \n%s\nwant\n%s\n%s", tt.name, got, want, problems(plan))
		}
	}
}

// TestContactForm7Layouts reads the ways people lay out a form by hand.
func TestContactForm7Layouts(t *testing.T) {
	for template, want := range map[string]string{
		"<p>Your Name (required)<br />\n    [text* your-name] </p>\n\n<p>Your Email (required)<br />\n    [email* your-email] </p>\n<p>[submit \"Send\"]</p>": `<label>Your Name (required) <input name="name" required></label>
<label>Your Email (required) <input type="email" name="email" required></label>
<button>Send</button>`,
		"[text* fn placeholder \"First name\"][text text-12 placeholder \"Last name\"]\nWe never share it.\n[email e]": `<label><input name="fn" placeholder="First name" aria-label="First name" required></label>
<label><input name="last-name" placeholder="Last name" aria-label="Last name"></label>
<label>We never share it. <input type="email" name="email"></label>
<button>Send</button>`,
		"<table><tr><td>Name</td><td>[text a]</td></tr><tr><td>E-mail</td><td>[email b]</td></tr></table>": `<label>Name <input name="name"></label>
<label>E-mail <input type="email" name="email"></label>
<button>Send</button>`,
		"First [text a1] Last [text a2] thanks": `<label>First <input name="first"></label>
<label>Last <input name="last"> <small>thanks</small></label>
<button>Send</button>`,
	} {
		site := wpsrc.NewSite()
		post := &wpsrc.Post{Title: "T", Meta: map[string][]string{"_form": {template}}}
		f := readCF7Form(site, post)
		f.finish()
		var b strings.Builder
		for _, part := range f.parts {
			if part.field != nil {
				b.WriteString(part.field.html())
			} else {
				b.WriteString(part.text + "\n")
			}
		}
		if !f.hasButton() {
			b.WriteString("<button>Send</button>")
		}
		if got := strings.TrimSpace(b.String()); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", template, got, want)
		}
	}
}
