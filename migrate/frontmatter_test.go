package migrate

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestFrontMatterKeepsOrderAndValues(t *testing.T) {
	fm := newFrontMatter()
	fm.Set("title", "Hello")
	fm.Set("date", "2020-01-02T09:30:00Z")
	fm.Set("tags", []string{"go", "hugo"})
	fm.Set("empty", "")
	fm.Set("wp_id", 7)
	fm.Set("title", "Hello again")
	fm.Delete("date")

	out, err := yaml.Marshal(fm)
	if err != nil {
		t.Fatalf("yaml.Marshal() error = %v", err)
	}
	want := "title: Hello again\ntags:\n    - go\n    - hugo\nwp_id: 7\n"
	if string(out) != want {
		t.Errorf("front matter =\n%s\nwant\n%s", out, want)
	}
}
