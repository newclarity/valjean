package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*PluginUntrustCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewPluginUntrustCmd, &PluginCmd{})
}

// PluginUntrustCmd removes a trusted author.
type PluginUntrustCmd struct {
	*cliutil.CmdBase
	arg string
}

// NewPluginUntrustCmd builds the plugin untrust command.
func NewPluginUntrustCmd() cliutil.Command {
	c := &PluginUntrustCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "untrust",
		Usage:       "plugin untrust <key>",
		Description: "Stop trusting an author",
		Order:       5,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "key", Usage: "The author's public key", Required: true, String: &c.arg},
		},
	})
	return c
}

// Handle runs the command.
func (c *PluginUntrustCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.UntrustAuthor(extensionsArgs(args), c.arg)
}
