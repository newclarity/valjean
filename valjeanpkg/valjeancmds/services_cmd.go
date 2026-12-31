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
		Description: "Set up a site's DNS and redirects at Cloudflare from its site file, changing only what differs",
		Order:       7,
	})
	return c
}

// servicesArg is the argument every services command takes.
type servicesArg struct {
	siteFile string
}

func (a *servicesArg) argDefs() []*cliutil.ArgDef {
	return []*cliutil.ArgDef{
		{Name: "site-file", Usage: "Site file with a dns or services part", Required: true, String: &a.siteFile, Example: "example.com.yaml"},
	}
}

func (a *servicesArg) args(args cliutil.HandleArgs) valjean.ServicesArgs {
	return valjean.ServicesArgs{
		Context:  args.Context,
		SiteFile: a.siteFile,
		Options:  args.OptionsAs[*valjean.Options](),
		Writer:   args.Writer,
	}
}
