package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*PluginTrustCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewPluginTrustCmd, &PluginCmd{})
}

// PluginTrustCmd adds an author whose extensions can be installed.
type PluginTrustCmd struct {
	*cliutil.CmdBase
	arg  string
	name string
}

// NewPluginTrustCmd builds the plugin trust command.
func NewPluginTrustCmd() cliutil.Command {
	c := &PluginTrustCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "trust",
		Usage:       "plugin trust --name <author> <key>",
		Description: "Trust the extensions an author signs",
		Order:       4,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "key", Usage: "The author's public key, from their own site", Required: true, String: &c.arg},
		},
		FlagSets: []*cliutil.FlagSet{
			{
				Name: "plugin trust",
				FlagDefs: []cliutil.FlagDef{
					{Name: "name", Usage: "What to call the author", Required: true, String: &c.name},
				},
			},
		},
	})
	return c
}

// Handle runs the command.
func (c *PluginTrustCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.TrustAuthor(extensionsArgs(args), c.arg, c.name)
}
