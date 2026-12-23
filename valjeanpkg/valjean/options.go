package valjean

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/exthost"
)

// SiteFlagName names the global flag that chooses the Hugo site.
const SiteFlagName = "site"

var _ cliutil.Options = (*Options)(nil)

// Options are valjean's global flags.
type Options struct {
	*cliutil.GlobalOptions
	// Site is the Hugo site's root; default the current directory.
	Site string
	// Extensions are the run's extensions; nil means none.
	Extensions *exthost.Host
}

// NewOptions builds a fresh Options value for each run.
func NewOptions() cliutil.Options {
	return &Options{
		GlobalOptions: cliutil.NewGlobalOptions(cliutil.GlobalOptionsArgs{
			Omit: []string{cliutil.TimeoutFlagName},
			Overrides: []cliutil.FlagDef{
				{Name: cliutil.ForceFlagName, Usage: "Write even when the output directories already hold pages, or overwrite site files"},
				{Name: cliutil.DryRunFlagName, Usage: "Plan and report without writing; convert --dry-run is check"},
			},
		}),
	}
}

// FlagDefs declares valjean's own global flags.
func (o *Options) FlagDefs() []cliutil.FlagDef {
	return []cliutil.FlagDef{
		{Name: SiteFlagName, Shortcut: 's', Usage: "Hugo site directory to write into", DefaultString: ".", String: &o.Site},
	}
}

// SiteDir returns the Hugo site's root as an absolute path.
func (o *Options) SiteDir() (dir dt.DirPath, err error) {
	return siteDir(o.Site)
}

func siteDir(site string) (dir dt.DirPath, err error) {
	return absDirPath(site)
}
