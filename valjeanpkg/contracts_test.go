package valjeanpkg_test

import (
	"testing"

	"github.com/newclarity/valjean-ext/contracttest"
	"github.com/newclarity/valjean/exthost"
	"github.com/newclarity/valjean/migrate"
	"github.com/newclarity/valjean/services"
	"github.com/newclarity/valjean/sitespec"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

// TestContracts checks .go-stability/contracts.json and schemas/ against the
// code. After a change that is meant, run: just contracts
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Args{
		Root:   "..",
		Update: *updateContracts,
		Since:  "v0.2.0 (2026-12-23)",
		Formats: []contracttest.Format{
			{Name: "config", Type: valjean.Config{}, Direction: "read", AllOptional: true},
			{Name: "site-file", Type: sitespec.Spec{}, Direction: "read", Tag: "yaml", OneOrMany: []any{sitespec.Targets{}}},
			{Name: "services", Type: services.Config{}, Direction: "read", AllOptional: true, OneOrMany: []any{services.Patterns{}}},
			{Name: "extensions", Type: exthost.StoreData{}, Direction: "read"},
			{Name: "extension-signature", Type: exthost.SignatureFile{}, Direction: "read"},
			{Name: "author-key", Type: exthost.KeyFile{}, Direction: "read"},
			{Name: "redirects", Type: migrate.Redirects{}, Direction: "written"},
			{Name: "comments", Type: []migrate.Comment{}, Direction: "written"},
			{Name: "terms", Type: map[string]map[string]string{}, Direction: "written"},
		},
		Env: []string{"CLOUDFLARE_API_TOKEN", "CLOUDFLARE_ACCOUNT_ID", "XDG_CONFIG_HOME"},
		Text: contracttest.TextOf(t, "..",
			[]string{"Printf", "Stderrf", "problem", "warn"},
			[]string{"exthost/internal/testext", "exthost/internal/testext/asexec", "exthost/internal/testext/asplugin", "services/cloudflare/cloudflaretest"}),
	})
}
