package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*PluginSignCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewPluginSignCmd, &PluginCmd{})
}

// PluginSignCmd signs an extension's program.
type PluginSignCmd struct {
	*cliutil.CmdBase
	arg string
	key string
}

// NewPluginSignCmd builds the plugin sign command.
func NewPluginSignCmd() cliutil.Command {
	c := &PluginSignCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "sign",
		Usage:       "plugin sign --key <file> <program>",
		Description: "For extension authors: sign a program",
		Order:       7,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "program", Usage: "The program to sign", Required: true, String: &c.arg, Example: "./gallery"},
		},
		FlagSets: []*cliutil.FlagSet{
			{
				Name: "plugin sign",
				FlagDefs: []cliutil.FlagDef{
					{Name: "key", Usage: "The secret key file plugin keygen wrote", Required: true, String: &c.key},
				},
			},
		},
	})
	return c
}

// Handle runs the command.
func (c *PluginSignCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.SignExtension(extensionsArgs(args), c.arg, c.key)
}
