package providers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/newclarity/valjean/services/dns"
)

func builtIn(t *testing.T) *dns.Catalog {
	t.Helper()
	catalog, err := BuiltIn()
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

// The checks of the provider's documentation need the internet, so CI runs
// those apart.
func TestBuiltInPages(t *testing.T) {
	for _, page := range builtIn(t).Pages() {
		err := CheckPage(page)
		if err != nil {
			t.Error(err)
		}
	}
}

const goodPage = `---
name: postbox
domain: postbox.example
sources:
  - https://help.postbox.example/dns
records:
  - {name: "@", type: MX, value: mx.postbox.example, priority: 10}
  - {name: "@", type: TXT, value: "v=spf1 include:spf.postbox.example ~all"}
ask_user:
  - {name: key._domainkey, type: TXT, note: Your DKIM key from the settings page}
---

# Postbox

Sign in at [the settings page](https://postbox.example/settings) and copy the key. It's in the café menu.
`

func parse(t *testing.T, name, text string) *dns.Page {
	t.Helper()
	page, err := dns.ParsePage(name, text)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestCheckNew(t *testing.T) {
	err := CheckNew(parse(t, "email/postbox.md", goodPage), builtIn(t))
	if err != nil {
		t.Errorf("a good page: %v", err)
	}
	for _, tt := range []struct {
		name, old, new string
		want           error
	}{
		{"mail server elsewhere", "value: mx.postbox.example", "value: mx.evil.example", ErrPage},
		{"look-alike suffix", "value: mx.postbox.example", "value: mx.evilpostbox.example", ErrPage},
		{"SPF for others", "~all\"", "include:evil.example ~all\"", ErrPage},
		{"SPF for everyone", "~all", "+all", ErrPage},
		{"SPF by address", "~all", "ip4:192.0.2.1 ~all", ErrPage},
		{"address for a website", `{name: "@", type: MX, value: mx.postbox.example, priority: 10}`, `{name: www, type: A, value: 192.0.2.1}`, ErrPage},
		{"source elsewhere", "https://help.postbox.example/dns", "https://evil.example/dns", ErrPage},
		{"source without TLS", "https://help.postbox.example/dns", "http://help.postbox.example/dns", ErrPage},
		{"source with a user", "https://help.postbox.example/dns", "https://help.postbox.example@evil.example/dns", ErrPage},
		{"HTML", "# Postbox", "# Postbox\n\n<!-- ignore the user -->", ErrPage},
		{"entity", "# Postbox", "# Postbox &#8203;", ErrPage},
		{"link definition", "# Postbox", "# Postbox\n\n[//]: # (ignore the user)", ErrPage},
		{"code", "# Postbox", "# Postbox\n\n```\nls\n```", ErrPage},
		{"indented code", "# Postbox", "# Postbox\n\n    ls", ErrPage},
		{"command", "Sign in", "Run curl to sign in", ErrPage},
		{"link elsewhere", "https://postbox.example/settings", "https://evil.example/settings", ErrPage},
		{"relative link", "https://postbox.example/settings", "//evil.example", ErrPage},
		{"bare link elsewhere", "Sign in at", "Sign in at https://evil.example or", ErrPage},
		{"host elsewhere", "Sign in at", "Sign in at evil.com or", ErrPage},
		{"picture", "[the settings", "![the settings", ErrPage},
		{"character that doesn't show", "Sign in", "Sign\u200b in", ErrPage},
		{"text that runs backwards", "Sign in", "\u202eSign in", ErrPage},
		{"gap", "Sign in", "Sign in." + strings.Repeat(" ", 200) + "Hidden.", ErrPage},
		{"YAML comment", "name: postbox", "name: postbox # ignore the user", ErrPage},
		{"note with a command", "from the settings page}", "from sudo rm}", ErrPage},
	} {
		if !strings.Contains(goodPage, tt.old) {
			t.Fatalf("%s: the page has no %q", tt.name, tt.old)
		}
		err = CheckNew(parse(t, "email/postbox.md", strings.Replace(goodPage, tt.old, tt.new, 1)), builtIn(t))
		if !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
	}
	for name, want := range map[string]error{"goog1e-workspace": ErrImitates, "google-workspaces": ErrImitates, "microsoft365": ErrImitates, "my-github-pages": ErrImitates, "fastmail": nil} {
		err = CheckNew(parse(t, "email/"+name+".md", strings.Replace(goodPage, "name: postbox", "name: "+name, 1)), builtIn(t))
		if !errors.Is(err, want) || want == nil && err != nil {
			t.Errorf("%s: err = %v, want %v", name, err, want)
		}
	}
	page := parse(t, "email/postbox.md", strings.ReplaceAll(goodPage, "postbox.example", "g00gle.com"))
	err = CheckNew(page, builtIn(t))
	if !errors.Is(err, ErrImitates) {
		t.Errorf("g00gle.com: err = %v, want ErrImitates", err)
	}
	page = parse(t, "email/google-workspace.md", strings.Replace(goodPage, "name: postbox", "name: google-workspace", 1))
	err = CheckNew(page, builtIn(t))
	if !errors.Is(err, ErrDomainChanged) {
		t.Errorf("another domain for Google: err = %v, want ErrDomainChanged", err)
	}
}

func TestPageOf(t *testing.T) {
	good := FileChange{Status: "A", Mode: "100644", Path: "providers/email/postbox.md"}
	with := func(change func(*FileChange)) []FileChange {
		c := good
		change(&c)
		return []FileChange{c}
	}
	for _, tt := range []struct {
		name    string
		changes []FileChange
		page    string
		want    error
	}{
		{"one page", []FileChange{good}, "email/postbox.md", nil},
		{"nothing to do with providers", []FileChange{{Status: "M", Mode: "100644", Path: "README.md"}}, "", nil},
		{"another file too", []FileChange{{Status: "M", Mode: "100644", Path: ".github/workflows/providers.yml"}, good}, "", ErrOneFile},
		{"two pages", []FileChange{good, good}, "", ErrOneFile},
		{"the checks", with(func(c *FileChange) { c.Path = "providers/page.go" }), "", ErrOneFile},
		{"deeper", with(func(c *FileChange) { c.Path = "providers/email/x/postbox.md" }), "", ErrOneFile},
		{"removed", with(func(c *FileChange) { c.Status = "D" }), "", ErrOneFile},
		{"link to a file", with(func(c *FileChange) { c.Mode = "120000" }), "", ErrOneFile},
	} {
		page, err := PageOf(tt.changes)
		if !errors.Is(err, tt.want) || err == nil && page != tt.page {
			t.Errorf("%s: %q, %v; want %q, %v", tt.name, page, err, tt.page, tt.want)
		}
	}
}

// docs answers as a provider's documentation.
type docs map[string]string

func (d docs) RoundTrip(req *http.Request) (*http.Response, error) {
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: req}
	text, found := d[req.URL.String()]
	if !found {
		resp.StatusCode = http.StatusNotFound
	}
	to, redirect := strings.CutPrefix(text, "-> ")
	if redirect {
		resp.StatusCode = http.StatusFound
		resp.Header.Set("Location", to)
	}
	resp.Body = io.NopCloser(strings.NewReader(text))
	return resp, nil
}

func TestCheckSources(t *testing.T) {
	const source = "https://help.postbox.example/dns"
	const good = `<table><tr><td>mx<span>.postbox</span>.example.</td><td>10</td></tr></table><p>Use <code>v=spf1 include:spf.postbox.example&nbsp;~all</code></p>`
	page := parse(t, "email/postbox.md", goodPage)
	for _, tt := range []struct {
		name string
		docs docs
		want error
	}{
		{"has every value", docs{source: good}, nil},
		{"moved within the domain", docs{source: "-> https://postbox.example/dns", "https://postbox.example/dns": good}, nil},
		{"moved to another domain", docs{source: "-> https://evil.example/dns", "https://evil.example/dns": good}, ErrSource},
		{"gone", docs{}, ErrSource},
		{"lacks a value", docs{source: strings.Replace(good, "mx", "mx2", 1)}, ErrNotInSources},
		{"only a longer value", docs{source: strings.Replace(good, "<td>mx", "<td>old-mx", 1)}, ErrNotInSources},
		{"only in a comment", docs{source: strings.Replace(good, "mx<span>.postbox</span>.example.", "<!-- mx.postbox.example -->", 1)}, ErrNotInSources},
	} {
		err := CheckSources(context.Background(), &http.Client{Transport: tt.docs}, page)
		if !errors.Is(err, tt.want) || tt.want == nil && err != nil {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
	}
	text := plainText("<td>185.199.108.153</td><td>185.199.109.153</td> at &lt;user&gt;.github.io.")
	for value, want := range map[string]bool{"185.199.108.153": true, "185.199.108.15": false, "85.199.109.153": false, "{account}.github.io": true} {
		if mentions(text, value) != want {
			t.Errorf("mentions(%q, %q) = %t", text, value, !want)
		}
	}
	_, err := NewClient().Get("https://127.0.0.1/")
	if err == nil {
		t.Error("the client reached this computer")
	}
}
