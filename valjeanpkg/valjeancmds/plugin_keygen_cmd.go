package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*PluginKeygenCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewPluginKeygenCmd, &PluginCmd{})
}

// PluginKeygenCmd makes an extension author's key pair.
type PluginKeygenCmd struct {
	*cliutil.CmdBase
	arg string
}

// NewPluginKeygenCmd builds the plugin keygen command.
func NewPluginKeygenCmd() cliutil.Command {
	c := &PluginKeygenCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "keygen",
		Usage:       "plugin keygen <file>",
		Description: "For extension authors: make a key to sign with",
		Order:       6,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "file", Usage: "Where to write the secret key", Required: true, String: &c.arg, Example: "author.key"},
		},
	})
	return c
}

// Handle runs the command.
func (c *PluginKeygenCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.GenerateAuthorKey(extensionsArgs(args), c.arg)
}
