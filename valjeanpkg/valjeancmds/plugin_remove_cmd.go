package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*PluginRemoveCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewPluginRemoveCmd, &PluginCmd{})
}

// PluginRemoveCmd uninstalls an extension.
type PluginRemoveCmd struct {
	*cliutil.CmdBase
	arg string
}

// NewPluginRemoveCmd builds the plugin remove command.
func NewPluginRemoveCmd() cliutil.Command {
	c := &PluginRemoveCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "remove",
		Usage:       "plugin remove <name>",
		Description: "Uninstall an extension",
		Order:       3,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "name", Usage: "The extension's name", Required: true, String: &c.arg, Example: "gallery"},
		},
	})
	return c
}

// Handle runs the command.
func (c *PluginRemoveCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.RemoveExtension(extensionsArgs(args), c.arg)
}
