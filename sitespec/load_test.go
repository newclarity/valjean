package sitespec

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/services/dns"
)

func writeSpec(t *testing.T, name, text string) dt.Filepath {
	t.Helper()
	fp := filepath.Join(t.TempDir(), name)
	err := os.WriteFile(fp, []byte(text), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	return dt.Filepath(fp)
}

func TestLoadFixture(t *testing.T) {
	spec, err := Load("../testdata/example/example.test.yaml")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if spec.Key != "example" {
		t.Errorf("key = %q", spec.Key)
	}
	if !reflect.DeepEqual(spec.PostTypes, []string{"post", "page"}) {
		t.Errorf("default post types = %v", spec.PostTypes)
	}
	cat := spec.Taxonomies["category"]
	if !reflect.DeepEqual(cat.Terms["news"], Targets{"news", "tags:announcements"}) {
		t.Errorf("news targets = %v", cat.Terms["news"])
	}
	if got, ok := cat.Terms["uncategorized"]; !ok || len(got) != 0 {
		t.Errorf("uncategorized should map to nothing, got %v (present %v)", got, ok)
	}
	if spec.Item(0, "/2021/dump-only") == nil {
		t.Errorf("Item() did not find the item by a path without its trailing slash")
	}
	fp, err := spec.Path("db.sql")
	if err != nil || filepath.Base(string(fp)) != "db.sql" || !filepath.IsAbs(string(fp)) {
		t.Errorf("Path() = %q, %v; want an absolute path beside the site file", fp, err)
	}
}

func TestTargetsForms(t *testing.T) {
	fp := writeSpec(t, "s.yaml", `key: s
domains: [s.test]
sources: {wxr: x.xml}
taxonomies:
  post_tag:
    terms:
      one: two
      many: [a, categories:b]
      gone: null
      empty: []
`)
	spec, err := Load(fp)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	terms := spec.Taxonomies["post_tag"].Terms
	want := map[string]Targets{"one": {"two"}, "many": {"a", "categories:b"}, "gone": {}, "empty": {}}
	for slug, w := range want {
		if len(terms[slug]) != len(w) || (len(w) > 0 && !reflect.DeepEqual(terms[slug], w)) {
			t.Errorf("%s → %v, want %v", slug, terms[slug], w)
		}
	}
}

func TestLoadRejects(t *testing.T) {
	tests := []struct {
		name string
		text string
		want error
	}{
		{"unknown key", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\ncolour: red\n", ErrParsingSiteFile},
		{"bad key", "key: Bad Key\ndomains: [s.test]\nsources: {wxr: x.xml}\n", ErrInvalidKey},
		{"no domains", "key: s\nsources: {wxr: x.xml}\n", ErrNoDomains},
		{"unknown dns key", "key: s\ndomains: [s.test]\ndns: {s.test: {mail: x}}\n", ErrParsingSiteFile},
		{"unknown services key", "key: s\ndomains: [s.test]\nservices: {bulk_redirects: {lists: x}}\n", ErrParsingSiteFile},
		{"bad action", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\nitems: [{path: /a/, action: delete}]\n", ErrInvalidAction},
		{"redirect without to", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\nitems: [{path: /a/, action: redirect}]\n", ErrRedirectNeedsTo},
		{"empty item", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\nitems: [{path: /a/}]\n", ErrEmptyItem},
		{"bad rule", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\nredirects: {rules: [{from: '(', to: /}]}\n", ErrInvalidRule},
		{"old_urls without a path", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\nredirects: {old_urls: [{column: old}]}\n", ErrInvalidURLFile},
		{"bad skip", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\nredirects: {skip: ['(']}\n", ErrInvalidSkip},
		{"empty skip", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\nredirects: {skip: ['']}\n", ErrInvalidSkip},
		{"bad term_pages", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\nredirects: {term_pages: {tags: archive}}\n", ErrInvalidTermPages},
		{"bad form", "key: s\ndomains: [s.test]\nforms: {each: {a: {name: b}}}\n", ErrParsingSiteFile},
		{"form as text", "key: s\ndomains: [s.test]\nforms: {each: {a: b}}\n", ErrParsingSiteFile},
		{"bad form key", "key: s\ndomains: [s.test]\nforms: {key: me@s.test}\n", ErrInvalidFormKey},
		{"bad target", "key: s\ndomains: [s.test]\nsources: {wxr: x.xml}\ntaxonomies: {category: {terms: {a: 'tags:'}}}\n", ErrInvalidTermTarget},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeSpec(t, "s.yaml", tt.text))
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestLoadAllDuplicateKeys(t *testing.T) {
	text := "key: same\ndomains: [s.test]\nsources: {wxr: x.xml}\n"
	_, err := LoadAll([]dt.Filepath{writeSpec(t, "a.yaml", text), writeSpec(t, "b.yaml", text)})
	if !errors.Is(err, ErrDuplicateKey) {
		t.Errorf("error = %v, want ErrDuplicateKey", err)
	}
}

func TestStarterParses(t *testing.T) {
	text := Starter(StarterArgs{
		Key:           "example-test",
		Domains:       []string{"example.test"},
		WXR:           "export.xml",
		Dump:          "db.sql",
		TablePrefix:   "wp_",
		Terms:         map[string]map[string]int{"category": {"news": 2}, "post_tag": {"go": 1}},
		TermNames:     map[string]map[string]string{"category": {"news": "News &amp; Notes"}},
		Redash:        false,
		UndashedCount: 1,
	})
	spec, err := Load(writeSpec(t, "example.test.yaml", text))
	if err != nil {
		t.Fatalf("the starter file does not load: %v\n%s", err, text)
	}
	if spec.Sources.TablePrefix != "wp_" || spec.Taxonomies["category"].Hugo != "categories" {
		t.Errorf("starter values lost: %+v", spec)
	}
}

func TestForms(t *testing.T) {
	text := "key: s\ndomains: [s.test]\nforms:\n  key: 11111111-aaaa\n  each:\n    a: {key: 22222222-bbbb}\n    b: []\n    c: {key: \"\"}\n    d:\n"
	spec, err := Load(writeSpec(t, "s.yaml", text))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a": "22222222-bbbb", "c": "11111111-aaaa", "d": "11111111-aaaa", "e": "11111111-aaaa"} {
		if spec.Forms.KeyFor(name) != want || spec.Forms.Each[name].Dropped() {
			t.Errorf("form %s: key %q, dropped %t", name, spec.Forms.KeyFor(name), spec.Forms.Each[name].Dropped())
		}
	}
	if !spec.Forms.Each["b"].Dropped() {
		t.Error("[] doesn't drop a form")
	}
}

func TestStarterForms(t *testing.T) {
	args := StarterArgs{Key: "s", Domains: []string{"s.test"}, WXR: "x.xml", Forms: true}
	short := Starter(args)
	if !strings.Contains(short, "# https://web3forms.com and paste it here.\nforms:\n  key: \"\"\n\n") || strings.Contains(short, "each") {
		t.Errorf("forms: isn't short:\n%s", short)
	}
	args.Full = true
	full := Starter(args)
	if !strings.Contains(full, "forms:\n  key: \"\"\n  # Settings for one form") {
		t.Errorf("no each: in:\n%s", full)
	}
	args.Forms = false
	if text := Starter(args); !strings.Contains(text, "# forms:\n#   key: \"\"\n#   # Settings for one form, by the name that check shows.\n#   each:\n#     # A form") {
		t.Errorf("no commented forms: in:\n%s", text)
	}
	args.Full = false
	if strings.Contains(Starter(args), "web3forms") {
		t.Error("a site without a form is asked for a key")
	}
}

// TestStarterFull checks that the full starter loads with every setting turned
// on, and that no key of the site file is missing from it.
func TestStarterFull(t *testing.T) {
	args := StarterArgs{Key: "s", Domains: []string{"s.test"}, WXR: "x.xml", Dump: "x.sql", TablePrefix: "wp_", Full: true}
	_, err := Load(writeSpec(t, "s.yaml", Starter(args)))
	if err != nil {
		t.Errorf("the full starter does not load: %v", err)
	}
	text := "key: s\ndomains: [s.test]\nslugs: {redash: true}\nsources:\n  wxr: x.xml\n  dump: x.sql\n  table_prefix: wp_\n"
	indented := func(settings []setting) {
		for _, s := range settings {
			text += "  " + strings.ReplaceAll(s.yaml, "\n", "\n  ") + "\n"
		}
	}
	indented(moreSources)
	text += "taxonomies:\n  post_tag:\n    hugo: tags\n"
	indented(moreTaxonomies)
	text += "forms:\n  key: \"\"\n"
	indented([]setting{moreForms})
	for _, s := range append(slices.Clone(moreSettings), morePostTypes, moreMenus, moreServices) {
		text += s.yaml + "\n"
	}
	_, err = Load(writeSpec(t, "s.yaml", text))
	if err != nil {
		t.Errorf("the settings do not load: %v\n%s", err, text)
	}
	for _, key := range yamlKeys(reflect.TypeFor[Spec](), map[reflect.Type]bool{}) {
		if key != "dns" && !regexp.MustCompile(`(^|[\s{,])`+key+":").MatchString(text) {
			t.Errorf("the full starter lacks the setting %q", key)
		}
	}
}

// yamlKeys lists the YAML keys of a type and the types in it, except those of
// the dns: part, which dns.Draft writes.
func yamlKeys(typ reflect.Type, seen map[reflect.Type]bool) (keys []string) {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || seen[typ] || typ == reflect.TypeFor[dns.Section]() {
		return nil
	}
	seen[typ] = true
	for f := range typ.Fields() {
		key, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if key == "-" || key == "" {
			continue
		}
		keys = append(append(keys, key), yamlKeys(f.Type, seen)...)
	}
	return keys
}

func TestNoSources(t *testing.T) {
	spec, err := Load(writeSpec(t, "s.yaml", "key: s\ndomains: [s.test]\ndns:\n  S.test:\n    records: [{name: a, type: A, value: 192.0.2.1}]\n"))
	if err != nil {
		t.Fatalf("a site file without sources should load for the dns commands: %v", err)
	}
	if spec.DNS["s.test"] == nil {
		t.Errorf("dns = %v, want its domain in lowercase", spec.DNS)
	}
	if !errors.Is(spec.CheckSources(), ErrNoSources) {
		t.Errorf("CheckSources() = %v, want ErrNoSources", spec.CheckSources())
	}
}

func TestOneDNSSectionPerDomain(t *testing.T) {
	dir := t.TempDir()
	var fps []dt.Filepath
	for _, name := range []string{"a", "b"} {
		fp := filepath.Join(dir, name+".yaml")
		err := os.WriteFile(fp, []byte("key: "+name+"\ndomains: ["+name+".s.test]\ndns: {s.test: {}}\n"), 0o644)
		if err != nil {
			t.Fatal(err)
		}
		fps = append(fps, dt.Filepath(fp))
	}
	_, err := LoadAll(fps)
	if !errors.Is(err, ErrDuplicateDNS) {
		t.Errorf("LoadAll() error = %v, want ErrDuplicateDNS", err)
	}
	spec, err := Load(fps[0])
	if err != nil {
		t.Fatal(err)
	}
	err = spec.CheckNeighbors()
	if !errors.Is(err, ErrDuplicateDNS) {
		t.Errorf("CheckNeighbors() = %v, want ErrDuplicateDNS", err)
	}
}

func TestMenus(t *testing.T) {
	for text, ok := range map[string]bool{
		"{a: main, b: [], c: footer}": true,
		"{a: main, b: main}":          false,
		"{a: Main}":                   false,
		"{a: [main, footer]}":         false,
	} {
		_, err := Parse([]byte("key: a\ndomains: [a.test]\nmenus: "+text+"\n"), "/x.yaml")
		if (err == nil) != ok || err != nil && !errors.Is(err, ErrInvalidMenu) {
			t.Errorf("menus: %s: error = %v", text, err)
		}
	}
}
