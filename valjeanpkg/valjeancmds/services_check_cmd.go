package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*ServicesCheckCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewServicesCheckCmd, &ServicesCmd{})
}

// ServicesCheckCmd fails when what is live differs from a services config.
type ServicesCheckCmd struct {
	*cliutil.CmdBase
	servicesArg
}

// NewServicesCheckCmd builds the services check command.
func NewServicesCheckCmd() cliutil.Command {
	c := &ServicesCheckCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "check",
		Usage:       "services check <services.json>",
		Description: "Fail when what is live differs from the config; print nothing when it doesn't",
		Order:       3,
		ArgDefs:     c.argDefs(),
	})
	return c
}

// Handle runs the command.
func (c *ServicesCheckCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.CheckServices(c.args(args))
}
