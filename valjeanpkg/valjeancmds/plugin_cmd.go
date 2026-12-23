package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

func init() {
	cliutil.RegisterCommand(NewPluginCmd)
}

// PluginCmd groups the commands for extensions.
type PluginCmd struct {
	*cliutil.CmdBase
}

// NewPluginCmd builds the plugin command.
func NewPluginCmd() cliutil.Command {
	c := &PluginCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "plugin",
		Usage:       "plugin <add|list|remove|trust|untrust|keygen|sign>",
		Description: "Install and manage extensions, which convert shortcodes and add commands",
		Order:       7,
	})
	return c
}

// extensionsArgs gathers what every plugin command needs from a run.
func extensionsArgs(args cliutil.HandleArgs) valjean.ExtensionsArgs {
	return valjean.ExtensionsArgs{
		Context: args.Context,
		Options: args.OptionsAs[*valjean.Options](),
		Config:  cliutil.ConfigAs[*valjean.Config](args.Config),
		Writer:  args.Writer,
		Input:   args.IO.Input(),
	}
}
