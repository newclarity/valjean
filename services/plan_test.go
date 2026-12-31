package services

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeProvider keeps resources in memory.
type fakeProvider struct {
	caps       Capabilities
	want, live []Resource
	failOn     string
}

func (p *fakeProvider) Capabilities() Capabilities       { return p.caps }
func (p *fakeProvider) Want(*Config) ([]Resource, error) { return p.want, nil }
func (p *fakeProvider) Live(context.Context, *Config) ([]Resource, error) {
	return slices.Clone(p.live), nil
}

func (p *fakeProvider) Status() map[string]DomainStatus  { return nil }
func (p *fakeProvider) Permissions(*Config) []Permission { return nil }

func (p *fakeProvider) Apply(_ context.Context, c Change) error {
	if c.Want.Key == p.failOn && p.failOn != "" {
		return errors.New("no luck")
	}
	p.live = slices.DeleteFunc(p.live, func(r Resource) bool { return r.Kind == c.Live.Kind && r.Key == c.Live.Key })
	if c.Action != Remove {
		p.live = append(p.live, c.Want)
	}
	return nil
}

func rule(key, target string) Resource {
	return Resource{Kind: WildcardRule, Key: key, Description: "about " + key, Fields: map[string]string{"target": target}}
}

func newFake() *fakeProvider {
	return &fakeProvider{
		caps: Capabilities{
			Kinds:  []Kind{RedirectList, WildcardRule},
			Limits: []Limit{{Name: "rules", Kind: WildcardRule, Max: 3}, {Name: "redirects", Kind: RedirectList, Items: true, Max: 5}},
		},
		want: []Resource{
			{Kind: RedirectList, Key: "old", Items: map[string]string{"/a": "/x", "/b": "/y"}},
			rule("cars", "/cars/"),
		},
	}
}

var testConfig = &Config{
	Domain:            "example.com",
	BulkRedirects:     &BulkRedirects{},
	WildcardRedirects: []WildcardRedirect{{}},
	RemoveRedirects:   []string{"boats"},
}

func plan(t *testing.T, p Provider) (lines []string) {
	t.Helper()
	pl, err := MakePlan(t.Context(), testConfig, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range pl.Changes {
		lines = append(lines, c.String())
		for _, d := range slices.Concat(c.Fields, c.Items) {
			lines = append(lines, "  "+d.String())
		}
	}
	return lines
}

func TestPlan(t *testing.T) {
	p := newFake()
	extra := rule("cars", "/old-cars/")
	extra.Fields["set by the provider"] = "x"
	p.live = []Resource{
		{Kind: RedirectList, Key: "old", Items: map[string]string{"/b": "/z", "/c": "/x"}},
		{Kind: RedirectList, Key: "not ours", Count: 2},
		extra,
		rule("not-ours", "/else/"),
		rule("boats", "/boats/"),
	}
	want := []string{
		"remove wildcard redirect boats (about boats)",
		"update redirect list old: 1 new, 1 changed, 1 removed",
		"  + /a -> /x",
		"  ~ /b -> /y (live: /z)",
		"  - /c -> /x",
		"update wildcard redirect cars (about cars)",
		"  ~ target -> /cars/ (live: /old-cars/)",
	}
	got := plan(t, p)
	if !slices.Equal(got, want) {
		t.Errorf("plan:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLimits(t *testing.T) {
	p := newFake()
	// Two more rules fit under 3 only because boats goes away.
	p.live = []Resource{rule("boats", "/b/"), rule("x", "/1/"), rule("y", "/2/"), {Kind: RedirectList, Key: "else", Count: 3}}
	got := plan(t, p)
	if len(got) != 5 {
		t.Errorf("plan = %q", got)
	}
	p.live[0] = rule("z", "/3/")
	p.live[3].Count = 4
	_, err := MakePlan(t.Context(), testConfig, p)
	if !errors.Is(err, ErrPassesLimit) || !strings.Contains(err.Error(), "limit=rules") || !strings.Contains(err.Error(), "limit=redirects") {
		t.Errorf("err = %v, want both limits named", err)
	}
	// Being over a limit already is no reason to fail when nothing is added.
	p.live = append(p.want, rule("x", "/1/"), rule("y", "/2/"), rule("z", "/3/"))
	got = plan(t, p)
	if len(got) != 0 {
		t.Errorf("plan = %q, want nothing", got)
	}
}

func TestOtherRef(t *testing.T) {
	for name, live := range map[string]Resource{
		"same settings":    {Kind: WildcardRule, Key: "abc123", Description: "else", Fields: map[string]string{"target": "/cars/"}},
		"same description": rule("abc123", "/else/"),
	} {
		p := newFake()
		if name == "same description" {
			live.Description = "about cars"
		}
		p.live = []Resource{live}
		_, err := MakePlan(t.Context(), testConfig, p)
		if !errors.Is(err, ErrOtherRef) || !strings.Contains(err.Error(), "live_ref=abc123") {
			t.Errorf("%s: err = %v, want the live ref", name, err)
		}
	}
	// Renaming a rule: its old ref is being removed.
	p := newFake()
	p.live = []Resource{rule("boats", "/cars/")}
	got := plan(t, p)
	if len(got) == 0 || !strings.HasPrefix(got[0], "remove") {
		t.Errorf("plan = %q", got)
	}
}

func TestUnsupported(t *testing.T) {
	p := newFake()
	p.caps.Kinds = []Kind{RedirectList}
	_, err := MakePlan(t.Context(), testConfig, p)
	if !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "wildcard_redirects") {
		t.Errorf("err = %v, want the key named", err)
	}
}

func TestApplyStopsAtFailure(t *testing.T) {
	p := newFake()
	p.failOn = "cars"
	pl, err := MakePlan(t.Context(), testConfig, p)
	if err != nil {
		t.Fatal(err)
	}
	done := 0
	err = pl.Apply(t.Context(), p, func(Change) { done++ })
	if !errors.Is(err, ErrApplying) || !strings.Contains(err.Error(), "cars") || done != 1 {
		t.Errorf("err = %v after %d changes, want ErrApplying after 1", err, done)
	}
	p.failOn = ""
	got := plan(t, p)
	if len(got) != 1 || got[0] != "add wildcard redirect cars (about cars)" {
		t.Errorf("the next plan = %q, want what was left", got)
	}
}

// site answers as the live site, after a few tries as a change spreads.
type site struct {
	calls     map[string]int
	redirects map[string]string
}

func (s site) RoundTrip(req *http.Request) (*http.Response, error) {
	url := req.URL.String()
	s.calls[url]++
	resp := &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: http.NoBody, Request: req}
	if s.redirects[url] != "" && s.calls[url] > 2 {
		resp.StatusCode = http.StatusMovedPermanently
		resp.Header.Set("Location", s.redirects[url])
	}
	return resp, nil
}

func TestChecker(t *testing.T) {
	cfg, err := loadConfig(t, goodConfig, goodList)
	if err != nil {
		t.Fatal(err)
	}
	s := site{calls: map[string]int{}, redirects: map[string]string{
		"https://example.com/2020/a/": "https://example.com/a/",
		"https://example.com/cars/x/": "https://example.com/tags/cars/",
	}}
	ch := NewChecker()
	ch.HTTPClient.Transport = s
	ch.Wait = time.Microsecond
	err = ch.Check(t.Context(), cfg)
	if err != nil || len(s.calls) != 2 {
		t.Errorf("err = %v, calls %v", err, s.calls)
	}
	s.redirects["https://example.com/cars/x/"] = "https://example.com/elsewhere/"
	err = ch.Check(t.Context(), cfg)
	if !errors.Is(err, ErrLiveRedirect) || !strings.Contains(err.Error(), "/cars/x/") || strings.Contains(err.Error(), "/2020/a/") {
		t.Errorf("err = %v, want only /cars/x/ named", err)
	}
}
