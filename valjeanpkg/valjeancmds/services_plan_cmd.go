package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*ServicesPlanCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewServicesPlanCmd, &ServicesCmd{})
}

// ServicesPlanCmd shows what services apply would change.
type ServicesPlanCmd struct {
	*cliutil.CmdBase
	servicesArg
}

// NewServicesPlanCmd builds the services plan command.
func NewServicesPlanCmd() cliutil.Command {
	c := &ServicesPlanCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "plan",
		Usage:       "services plan <services.json>",
		Description: "Show what apply would change; change nothing",
		Order:       1,
		ArgDefs:     c.argDefs(),
	})
	return c
}

// Handle runs the command.
func (c *ServicesPlanCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.PlanServices(c.args(args))
}
