package main

import (
	"slices"
	"testing"

	"github.com/newclarity/valjean/providers"
)

func TestParseChanges(t *testing.T) {
	const id = "0123456789012345678901234567890123456789"
	got := parseChanges(":000000 100644 " + id + " " + id + " A\x00providers/email/a b.md\x00" +
		":100644 120000 " + id + " " + id + " T\x00README.md\x00")
	want := []providers.FileChange{
		{Mode: "100644", Status: "A", Path: "providers/email/a b.md"},
		{Mode: "120000", Status: "T", Path: "README.md"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("parseChanges() = %+v, want %+v", got, want)
	}
	if parseChanges("") != nil {
		t.Error("no output gives changes")
	}
}
