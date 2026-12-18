package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
)

var _ cliutil.CommandHandler = (*HelpCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewHelpCmd)
}

// HelpCmd shows help for the app or one command.
type HelpCmd struct {
	*cliutil.CmdBase
	topic []string
}

// NewHelpCmd builds the help command.
func NewHelpCmd() cliutil.Command {
	c := &HelpCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "help",
		Usage:       "help [command]",
		Description: "Show help information",
		Order:       99,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "command", Usage: "Command to explain", Strings: &c.topic},
		},
	})
	return c
}

// Handle shows the main help, or one command's help.
func (c *HelpCmd) Handle(args cliutil.HandleArgs) (err error) {
	if len(c.topic) == 0 {
		err = cliutil.ShowMainHelp(args.UsageArgs())
		goto end
	}
	err = cliutil.ShowCmdHelp(c.topic, args.UsageArgs())
end:
	return err
}
