package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*RedirectsBuildCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewRedirectsBuildCmd, &RedirectsCmd{})
}

// RedirectsBuildCmd writes the redirect list.
type RedirectsBuildCmd struct {
	*cliutil.CmdBase
	redirectsFlags
}

// NewRedirectsBuildCmd builds the redirects build command.
func NewRedirectsBuildCmd() cliutil.Command {
	c := &RedirectsBuildCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "build",
		Usage:       "redirects build [--public <dir>] [--list <file>] [<site.yaml>...]",
		Description: "Write the redirect list",
		Order:       1,
		ArgDefs:     c.argDefs(),
		FlagSets: []*cliutil.FlagSet{
			{Name: "redirects-build", FlagDefs: c.flagDefs()},
		},
	})
	return c
}

// Handle writes the redirect list.
func (c *RedirectsBuildCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.BuildRedirects(c.args(args))
}
