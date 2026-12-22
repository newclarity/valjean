package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*RedirectsCheckCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewRedirectsCheckCmd, &RedirectsCmd{})
}

// RedirectsCheckCmd fails when the redirect list is out of date.
type RedirectsCheckCmd struct {
	*cliutil.CmdBase
	redirectsFlags
}

// NewRedirectsCheckCmd builds the redirects check command.
func NewRedirectsCheckCmd() cliutil.Command {
	c := &RedirectsCheckCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "check",
		Usage:       "redirects check [--public <dir>] [--list <file>] [<site.yaml>...]",
		Description: "Fail when the redirect list is out of date; print nothing when it is not",
		Order:       2,
		ArgDefs:     c.argDefs(),
		FlagSets: []*cliutil.FlagSet{
			{Name: "redirects-check", FlagDefs: c.flagDefs()},
		},
	})
	return c
}

// Handle fails when the redirect list is out of date.
func (c *RedirectsCheckCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.CheckRedirects(c.args(args))
}
