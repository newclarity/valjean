package services

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// Provider reads and changes what is live at one company. It gets and gives
// plain data only, so that a provider could run as a separate program.
//
// Experimental: with one provider so far, expect this to change when the
// second one is added.
type Provider interface {
	// Capabilities says what the provider can do, and how much of it.
	Capabilities() Capabilities
	// Want turns the config into resources as this provider stores them, in
	// the order to create them. It comes after Live, and calls no one.
	Want(cfg *Config) ([]Resource, error)
	// Live reads every resource of the kinds the config uses. That includes
	// those the config doesn't name, since they count toward limits.
	Live(ctx context.Context, cfg *Config) ([]Resource, error)
	// Apply makes one change from a plan made with what Live returned, and
	// returns once it is done.
	Apply(ctx context.Context, change Change) error
}

// Capabilities is what a provider supports.
type Capabilities struct {
	Kinds  []Kind
	Limits []Limit
}

// Limit is the most a provider allows of one kind of resource.
type Limit struct {
	// Name is the limit in the provider's own words.
	Name string
	Kind Kind
	// Items counts the items in the resources, not the resources.
	Items bool
	Max   int
}

// ProviderArgs is what a Factory needs.
type ProviderArgs struct {
	// SettingsDir is the config's settings_dir, where secrets are kept.
	SettingsDir string
	// Settings is the config section named after the provider, or nil.
	Settings json.RawMessage
	// HTTPClient sends the provider's requests.
	HTTPClient *http.Client
}

// Factory makes a provider. It checks the settings but calls no one.
type Factory func(args ProviderArgs) (Provider, error)

// dnsProviders holds the registered DNS providers, which also do redirects.
var dnsProviders = map[string]Factory{}

// RegisterDNSProvider adds a provider that dns.provider can name. Call it
// from an init function. It panics when the name is taken.
func RegisterDNSProvider(name string, factory Factory) {
	if dnsProviders[name] != nil {
		panic("services.RegisterDNSProvider: " + name + " is already registered")
	}
	dnsProviders[name] = factory
}

// OpenDNSProvider makes the provider the config names under dns.
func OpenDNSProvider(cfg *Config, client *http.Client) (p Provider, err error) {
	var factory Factory

	factory = dnsProviders[cfg.DNS.Provider]
	if factory == nil {
		err = unknownProvider("dns", cfg.DNS.Provider, dnsProviderNames())
		goto end
	}
	p, err = factory(ProviderArgs{
		SettingsDir: cfg.SettingsDir,
		Settings:    cfg.Settings[cfg.DNS.Provider],
		HTTPClient:  client,
	})
end:
	return p, err
}

func dnsProviderNames() (names []string) {
	for name := range dnsProviders {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func unknownProvider(role, name string, known []string) error {
	return NewErr(ErrUnknownProvider, "key", role+".provider", "value", name, "known", strings.Join(known, ", "))
}
