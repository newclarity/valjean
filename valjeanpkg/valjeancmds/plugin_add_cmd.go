package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*PluginAddCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewPluginAddCmd, &PluginCmd{})
}

// PluginAddCmd checks a program and installs it as an extension.
type PluginAddCmd struct {
	*cliutil.CmdBase
	arg string
	yes bool
}

// NewPluginAddCmd builds the plugin add command.
func NewPluginAddCmd() cliutil.Command {
	c := &PluginAddCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "add",
		Usage:       "plugin add <program>",
		Description: "Check a signed extension, show what it does and install it",
		Order:       1,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "program", Usage: "The extension's program, with its .sig file beside it", Required: true, String: &c.arg, Example: "./gallery"},
		},
		FlagSets: []*cliutil.FlagSet{
			{
				Name: "plugin add",
				FlagDefs: []cliutil.FlagDef{
					{Name: "yes", Shortcut: 'y', Usage: "Install without asking", Bool: &c.yes},
				},
			},
		},
	})
	return c
}

// Handle runs the command.
func (c *PluginAddCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.AddExtension(extensionsArgs(args), c.arg, c.yes)
}
