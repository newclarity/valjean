package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*PluginListCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewPluginListCmd, &PluginCmd{})
}

// PluginListCmd lists the extensions and trusted authors.
type PluginListCmd struct {
	*cliutil.CmdBase
}

// NewPluginListCmd builds the plugin list command.
func NewPluginListCmd() cliutil.Command {
	c := &PluginListCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "list",
		Usage:       "plugin list",
		Description: "List extensions and the authors you trust",
		Order:       2,
	})
	return c
}

// Handle runs the command.
func (c *PluginListCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.ListExtensions(extensionsArgs(args))
}
