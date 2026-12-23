package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"

	// Blank imports register the providers.
	_ "github.com/newclarity/valjean/services/cloudflare"
)

func init() {
	cliutil.RegisterCommand(NewServicesCmd)
}

// ServicesCmd groups the commands for the services in front of a site.
type ServicesCmd struct {
	*cliutil.CmdBase
}

// NewServicesCmd builds the services command.
func NewServicesCmd() cliutil.Command {
	c := &ServicesCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "services",
		Usage:       "services <plan|apply|check>",
		Description: "Set up a site's redirects at Cloudflare from a config file, changing only what differs",
		Order:       6,
	})
	return c
}

// servicesArg is the argument every services command takes.
type servicesArg struct {
	configFile string
}

func (a *servicesArg) argDefs() []*cliutil.ArgDef {
	return []*cliutil.ArgDef{
		{Name: "config-file", Usage: "Services config (JSON)", Required: true, String: &a.configFile, Example: "services.json"},
	}
}

func (a *servicesArg) args(args cliutil.HandleArgs) valjean.ServicesArgs {
	return valjean.ServicesArgs{
		Context:    args.Context,
		ConfigFile: a.configFile,
		Options:    args.OptionsAs[*valjean.Options](),
		Writer:     args.Writer,
	}
}
