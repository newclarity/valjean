package cloudflare

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/newclarity/valjean/services"
	"github.com/newclarity/valjean/services/cloudflare/cloudflaretest"
)

type object = cloudflaretest.Object

func testConfig() *services.Config {
	return &services.Config{
		Domain: "example.com",
		DNS:    services.Role{Provider: Name},
		BulkRedirects: &services.BulkRedirects{
			List: "example_old_urls",
			Ref:  "old-urls",
			Redirects: []services.Redirect{
				{Source: "/a", Target: "/new-a/"},
				{Source: "/a/", Target: "/new-a/"},
				{Source: "/b.aspx", Target: "https://other.example/b"},
				{Source: "/c/", Target: "/c-new/#part"},
				{Source: "/d/", Target: "/new-d/"},
			},
		},
		WildcardRedirects: []services.WildcardRedirect{
			{
				Ref: "old-feeds", Description: "Old feeds → /feed/", Target: "/feed/", SameHost: true,
				Path:   services.Patterns{"*/feed", "*/feed/*", "/comments/feed*"},
				Except: []string{"/feed", "/feed/"},
			},
			{Ref: "old-cars", Description: "Old cars", Path: services.Patterns{"/cars/*"}, Target: "/tags/cars/"},
		},
	}
}

func newProvider(t *testing.T, s *cloudflaretest.Server) *Provider {
	t.Helper()
	t.Setenv(tokenVar, cloudflaretest.Token)
	t.Setenv(accountVar, "")
	made, err := New(services.ProviderArgs{HTTPClient: s.Client()})
	if err != nil {
		t.Fatal(err)
	}
	p := made.(*Provider)
	p.poll, p.busyWait = time.Microsecond, time.Microsecond
	return p
}

func makePlan(t *testing.T, s *cloudflaretest.Server, cfg *services.Config) (*services.Plan, *Provider) {
	t.Helper()
	p := newProvider(t, s)
	plan, err := services.MakePlan(t.Context(), cfg, p)
	if err != nil {
		t.Fatal(err)
	}
	return plan, p
}

func apply(t *testing.T, s *cloudflaretest.Server, cfg *services.Config) {
	t.Helper()
	plan, p := makePlan(t, s, cfg)
	err := plan.Apply(t.Context(), p, func(services.Change) {})
	if err != nil {
		t.Fatal(err)
	}
	plan, _ = makePlan(t, s, cfg)
	if len(plan.Changes) != 0 {
		t.Errorf("planning again after an apply gives %v, want nothing", plan.Changes)
	}
}

func changes(plan *services.Plan) (lines []string) {
	for _, c := range plan.Changes {
		lines = append(lines, c.String())
	}
	return lines
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestApplyToEmptyAccount(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	plan, _ := makePlan(t, s, testConfig())
	want := []string{
		"add redirect list example_old_urls (Old URLs of example.com): 5 new, 0 changed, 0 removed",
		"add redirect list rule old-urls (Old URLs of example.com)",
		"add wildcard redirect old-feeds (Old feeds → /feed/)",
		"add wildcard redirect old-cars (Old cars)",
	}
	if !slices.Equal(changes(plan), want) {
		t.Errorf("plan = %q, want %q", changes(plan), want)
	}
	if len(s.Writes()) != 0 {
		t.Errorf("planning wrote: %q", s.Writes())
	}
	apply(t, s, testConfig())

	item := s.List("example_old_urls").Items[1]
	wantItem := object{
		"source_url": "example.com/a/", "target_url": "https://example.com/new-a/", "status_code": 301.0,
		"include_subdomains": false, "subpath_matching": false, "preserve_query_string": false, "preserve_path_suffix": true,
	}
	if !reflect.DeepEqual(item, wantItem) {
		t.Errorf("item = %v, want %v", item, wantItem)
	}
	for _, tt := range []struct{ phase, ref, want string }{
		{cloudflaretest.SinglePhase, "old-cars", `{"action":"redirect","action_parameters":{"from_value":{"preserve_query_string":false,"status_code":301,"target_url":{"value":"https://example.com/tags/cars/"}}},"description":"Old cars","enabled":true,"expression":"http.request.uri.path wildcard r\"/cars/*\"","ref":"old-cars"}`},
		{cloudflaretest.SinglePhase, "old-feeds", `{"action":"redirect","action_parameters":{"from_value":{"preserve_query_string":false,"status_code":301,"target_url":{"expression":"concat(\"https://\", http.host, \"/feed/\")"}}},"description":"Old feeds → /feed/","enabled":true,"expression":"((http.request.uri.path wildcard r\"*/feed\" or http.request.uri.path wildcard r\"*/feed/*\" or http.request.uri.path wildcard r\"/comments/feed*\") and not http.request.uri.path in {\"/feed\" \"/feed/\"})","ref":"old-feeds"}`},
		{cloudflaretest.BulkPhase, "old-urls", `{"action":"redirect","action_parameters":{"from_list":{"key":"http.request.full_uri","name":"example_old_urls"}},"description":"Old URLs of example.com","enabled":true,"expression":"http.request.full_uri in $example_old_urls","ref":"old-urls"}`},
	} {
		rule := s.Rule(tt.phase, tt.ref)
		delete(rule, "id")
		if jsonOf(t, rule) != tt.want {
			t.Errorf("rule %s =\n%s\nwant\n%s", tt.ref, jsonOf(t, rule), tt.want)
		}
	}
}

func item(source, target string) object {
	return object{"source_url": source, "target_url": target, "status_code": 301}
}

// seed sets up an account that has other people's things in it, and an older
// version of ours.
func seed(s *cloudflaretest.Server) {
	s.Lists = []*cloudflaretest.List{
		{ID: "l1", Name: "blocked", Kind: "ip"},
		{ID: "l2", Name: "theirs", Kind: "redirect", Items: []object{item("else.example/", "https://else.example/x")}},
		{ID: "l3", Name: "example_old_urls", Kind: "redirect", Description: "By hand", Items: []object{
			item("https://example.com/a", "https://example.com/new-a/"),
			{"source_url": "example.com/a/", "target_url": "https://example.com/new-a/"}, // no status: 301
			item("example.com/b.aspx", "https://example.com/wrong"),
			{"source_url": "example.com/c/", "target_url": "https://example.com/c-new/#part", "status_code": 302, "subpath_matching": true},
			item("example.com/gone", "https://example.com/"),
		}},
	}
	s.Rules[cloudflaretest.BulkPhase] = []object{
		{"id": "r1", "ref": "theirs", "description": "Theirs", "action": "redirect", "expression": "http.request.full_uri in $theirs",
			"action_parameters": object{"from_list": object{"name": "theirs", "key": "http.request.full_uri"}}},
		{"id": "r2", "ref": "old-urls", "description": "By hand", "action": "redirect", "enabled": false, "expression": "http.request.full_uri in $example_old_urls",
			"action_parameters": object{"from_list": object{"name": "example_old_urls", "key": "http.request.full_uri"}}},
	}
	s.Rules[cloudflaretest.SinglePhase] = []object{
		{"id": "r3", "description": "Theirs, without a ref", "action": "redirect", "expression": "true",
			"action_parameters": object{"from_value": object{"target_url": object{"value": "https://else.example/"}}}},
		{"id": "r4", "ref": "old-cars", "description": "Old cars", "action": "redirect", "expression": `http.request.uri.path wildcard r"/cars/*"`,
			"action_parameters": object{"from_value": object{"status_code": 302, "target_url": object{"value": "https://example.com/tags/cars/"}}}},
		{"id": "r5", "ref": "old-boats", "description": "Old boats", "action": "redirect", "expression": `http.request.uri.path wildcard r"/boats/*"`,
			"action_parameters": object{"from_value": object{"target_url": object{"value": "https://example.com/"}}}},
	}
}

func TestApplyChangesOnlyWhatIsNamed(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	seed(s)
	cfg := testConfig()
	cfg.RemoveRedirects = []string{"old-boats"}
	theirs := []string{
		jsonOf(t, s.Lists[0]), jsonOf(t, s.Lists[1]),
		jsonOf(t, s.Rules[cloudflaretest.BulkPhase][0]), jsonOf(t, s.Rules[cloudflaretest.SinglePhase][0]),
	}

	plan, _ := makePlan(t, s, cfg)
	want := []string{
		"remove wildcard redirect old-boats (Old boats)",
		"update redirect list example_old_urls (Old URLs of example.com): 1 new, 2 changed, 1 removed",
		"update redirect list rule old-urls (Old URLs of example.com)",
		"add wildcard redirect old-feeds (Old feeds → /feed/)",
		"update wildcard redirect old-cars (Old cars)",
	}
	if !slices.Equal(changes(plan), want) {
		t.Errorf("plan = %q, want %q", changes(plan), want)
	}
	wantItem := services.Diff{Name: "example.com/c/", Live: "https://example.com/c-new/#part [status 302, subpath matching]", Want: "https://example.com/c-new/#part"}
	if !slices.Contains(plan.Changes[1].Items, wantItem) {
		t.Errorf("items = %v, want %v", plan.Changes[1].Items, wantItem)
	}

	apply(t, s, cfg)
	after := []string{
		jsonOf(t, s.Lists[0]), jsonOf(t, s.Lists[1]),
		jsonOf(t, s.Rules[cloudflaretest.BulkPhase][0]), jsonOf(t, s.Rules[cloudflaretest.SinglePhase][0]),
	}
	if !slices.Equal(after, theirs) {
		t.Errorf("what the config doesn't name changed:\n%q\nwant\n%q", after, theirs)
	}
	if s.Rule(cloudflaretest.SinglePhase, "old-boats") != nil {
		t.Error("old-boats is still there")
	}
	if s.Rule(cloudflaretest.BulkPhase, "old-urls")["description"] != "By hand" {
		t.Error("the list rule lost its description, which the config doesn't set")
	}
	// PUT on a phase or ruleset would replace everyone's rules.
	for _, w := range s.Writes() {
		if strings.HasPrefix(w, "PUT") && !strings.HasSuffix(w, "/lists/l3/items") {
			t.Errorf("sent %s", w)
		}
	}
}

func TestSchemeDuplicateShows(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	cfg := testConfig()
	apply(t, s, cfg)
	l := s.List("example_old_urls")
	l.Items = append(l.Items, item("http://example.com/a", "https://example.com/new-a/"))
	plan, _ := makePlan(t, s, cfg)
	if len(plan.Changes) != 1 || len(plan.Changes[0].Items) != 1 || plan.Changes[0].Items[0].Name != "http://example.com/a" {
		t.Errorf("plan = %+v, want the second entry removed", plan.Changes)
	}
}

func TestLimits(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	for range 9 {
		s.Rules[cloudflaretest.SinglePhase] = append(s.Rules[cloudflaretest.SinglePhase], object{"ref": "x" + jsonOf(t, len(s.Rules[cloudflaretest.SinglePhase]))})
	}
	big := make([]object, 9_996)
	s.Lists = []*cloudflaretest.List{{ID: "l1", Name: "theirs", Kind: "redirect", Items: big}}
	_, err := services.MakePlan(t.Context(), testConfig(), newProvider(t, s))
	if !errors.Is(err, services.ErrPassesLimit) || !strings.Contains(err.Error(), "Single Redirects") || !strings.Contains(err.Error(), "planned=10001") {
		t.Errorf("err = %v, want both limits, counting what the config doesn't name", err)
	}
	p := newProvider(t, s)
	p.settings.Plan = "pro"
	_, err = services.MakePlan(t.Context(), testConfig(), p)
	if err != nil {
		t.Errorf("on the pro plan: %v", err)
	}
}

func TestErrors(t *testing.T) {
	for _, tt := range []struct {
		name  string
		setup func(*cloudflaretest.Server, *services.Config)
		want  error
		names string
	}{
		{"bad token", func(*cloudflaretest.Server, *services.Config) { t.Setenv(tokenVar, "wrong") }, ErrUnauthorized, "GET /zones?name=example.com"},
		{"no permission for lists", func(s *cloudflaretest.Server, _ *services.Config) {
			s.Forbidden = []string{"/accounts/account-1/rules/lists"}
		}, ErrUnauthorized, "Account Filter Lists"},
		{"no permission for list rules", func(s *cloudflaretest.Server, _ *services.Config) {
			s.Forbidden = []string{"/accounts/account-1/rulesets"}
		}, ErrUnauthorized, "Bulk URL Redirects"},
		{"no permission for rules", func(s *cloudflaretest.Server, _ *services.Config) { s.Forbidden = []string{"/zones/zone-1"} }, ErrUnauthorized, "Single Redirect"},
		{"no zone", func(s *cloudflaretest.Server, _ *services.Config) { s.Domain = "else.example" }, ErrNoZone, "example.com"},
		{"zones in two accounts", func(s *cloudflaretest.Server, _ *services.Config) { s.Zones = 2 }, ErrManyZones, accountVar},
		{"list of IP addresses", func(s *cloudflaretest.Server, _ *services.Config) {
			s.Lists = []*cloudflaretest.List{{ID: "l", Name: "example_old_urls", Kind: "ip"}}
		}, ErrWrongListKind, "example_old_urls"},
		{"list name", func(_ *cloudflaretest.Server, cfg *services.Config) { cfg.BulkRedirects.List = "old-urls" }, ErrInvalidListName, "bulk_redirects.list"},
		{"live under another ref", func(s *cloudflaretest.Server, _ *services.Config) {
			seed(s)
			s.Rules[cloudflaretest.SinglePhase][1]["ref"] = "0a1b2c"
		}, services.ErrOtherRef, "live_ref=0a1b2c"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := cloudflaretest.New(t, "example.com")
			cfg := testConfig()
			p := newProvider(t, s)
			tt.setup(s, cfg)
			_, err := services.MakePlan(t.Context(), cfg, p)
			if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.names) {
				t.Errorf("err = %v, want %v naming %s", err, tt.want, tt.names)
			}
			if err != nil && strings.Contains(err.Error(), "wrong") {
				t.Errorf("the token is in the error: %v", err)
			}
		})
	}
}

func TestAccountPicksZone(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	s.Zones = 2
	p := newProvider(t, s)
	t.Setenv(accountVar, cloudflaretest.Account)
	_, err := services.MakePlan(t.Context(), testConfig(), p)
	if err != nil {
		t.Error(err)
	}
}

func TestBusy(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	s.Busy = 3
	apply(t, s, testConfig())

	s = cloudflaretest.New(t, "example.com")
	s.Busy = 1000
	plan, p := makePlan(t, s, testConfig())
	err := plan.Apply(t.Context(), p, func(services.Change) {})
	if !errors.Is(err, ErrRateLimited) {
		t.Errorf("err = %v, want ErrRateLimited", err)
	}
}

func TestFailedUpdate(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	s.FailUpdates = true
	plan, p := makePlan(t, s, testConfig())
	err := plan.Apply(t.Context(), p, func(services.Change) {})
	if !errors.Is(err, ErrListUpdate) || !strings.Contains(err.Error(), "duplicate items") {
		t.Errorf("err = %v, want Cloudflare's reason", err)
	}
	// The list exists now, without its items. The next apply finishes the job.
	s.FailUpdates = false
	apply(t, s, testConfig())
}

func TestTokenFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv(tokenVar, "")
	t.Setenv(accountVar, "")
	_, err := loadCredentials("")
	if !errors.Is(err, ErrNoToken) {
		t.Errorf("no token anywhere: err = %v", err)
	}
	_, err = loadCredentials("example-site")
	if !errors.Is(err, ErrNoToken) {
		t.Errorf("no token file: err = %v", err)
	}
	file := filepath.Join(dir, "example-site", tokenFile)
	err = os.MkdirAll(filepath.Dir(file), 0o700)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(file, []byte("CLOUDFLARE_API_TOKEN='from-file'\nCLOUDFLARE_ACCOUNT_ID=acct\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	c, err := loadCredentials("example-site")
	if err != nil || c != (credentials{token: "from-file", account: "acct"}) {
		t.Errorf("credentials = %v, %v", c, err)
	}
	t.Setenv(tokenVar, "from-env")
	c, err = loadCredentials("example-site")
	if err != nil || c.token != "from-env" {
		t.Errorf("credentials = %v, %v; want the environment to win", c, err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	t.Setenv(tokenVar, "")
	err = os.Chmod(file, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = loadCredentials("example-site")
	if !errors.Is(err, ErrTokenFileOpen) {
		t.Errorf("a token file others can read: err = %v", err)
	}
}

func TestSettings(t *testing.T) {
	for _, text := range []string{`{"plan": "gratis"}`, `{"plam": "free"}`, `[]`} {
		_, err := New(services.ProviderArgs{Settings: []byte(text)})
		if !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("%s: err = %v, want ErrInvalidSettings", text, err)
		}
	}
}

func TestSubdomain(t *testing.T) {
	s := cloudflaretest.New(t, "example.com")
	blog := testConfig()
	blog.Domain = "blog.example.com"
	apply(t, s, blog)

	source := s.List("example_old_urls").Items[0]["source_url"]
	if source != "blog.example.com/a" {
		t.Errorf("source = %v, want it on the subdomain", source)
	}
	for ref, want := range map[string]string{
		"old-cars":  `(http.host eq "blog.example.com" and http.request.uri.path wildcard r"/cars/*")`,
		"old-feeds": `(http.host eq "blog.example.com" and ((http.request.uri.path wildcard r"*/feed" or http.request.uri.path wildcard r"*/feed/*" or http.request.uri.path wildcard r"/comments/feed*") and not http.request.uri.path in {"/feed" "/feed/"}))`,
	} {
		got := s.Rule(cloudflaretest.SinglePhase, ref)["expression"]
		if got != want {
			t.Errorf("%s = %v, want %s", ref, got, want)
		}
	}

	// Neither another subdomain nor the domain itself may take over the
	// blog's rules, but each can have the same ones under its own refs.
	for i, domain := range []string{"store.example.com", "example.com"} {
		cfg := testConfig()
		cfg.Domain = domain
		cfg.BulkRedirects.List = "other_" + strings.Repeat("x", i+1)
		cfg.BulkRedirects.Ref = cfg.BulkRedirects.List
		_, err := services.MakePlan(t.Context(), cfg, newProvider(t, s))
		if !errors.Is(err, services.ErrOtherSite) || !strings.Contains(err.Error(), "ref=old-cars") {
			t.Errorf("%s: err = %v, want ErrOtherSite naming the ref", domain, err)
		}
		for j := range cfg.WildcardRedirects {
			cfg.WildcardRedirects[j].Ref += "-" + cfg.BulkRedirects.List
		}
		apply(t, s, cfg)
	}
	plan, _ := makePlan(t, s, blog)
	if len(plan.Changes) != 0 {
		t.Errorf("the other sites changed the blog's redirects: %v", changes(plan))
	}
}

func TestSubdomainWithItsOwnZone(t *testing.T) {
	s := cloudflaretest.New(t, "blog.example.com")
	cfg := testConfig()
	cfg.Domain = "blog.example.com"
	apply(t, s, cfg)
	got := s.Rule(cloudflaretest.SinglePhase, "old-cars")["expression"]
	if got != `http.request.uri.path wildcard r"/cars/*"` {
		t.Errorf("expression = %v, want no host in it", got)
	}
}
