package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*ServicesApplyCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewServicesApplyCmd, &ServicesCmd{})
}

// ServicesApplyCmd makes what is live match a site file.
type ServicesApplyCmd struct {
	*cliutil.CmdBase
	servicesArg
}

// NewServicesApplyCmd builds the services apply command.
func NewServicesApplyCmd() cliutil.Command {
	c := &ServicesApplyCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "apply",
		Usage:       "services apply <site.yaml>",
		Description: "Make what is live match the site file, then confirm it",
		Order:       2,
		ArgDefs:     c.argDefs(),
	})
	return c
}

// Handle runs the command.
func (c *ServicesApplyCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.ApplyServices(c.args(args))
}
