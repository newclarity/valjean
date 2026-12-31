package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*VersionCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewVersionCmd)
}

// VersionCmd says which copy of the program this is.
type VersionCmd struct {
	*cliutil.CmdBase
}

// NewVersionCmd builds the version command.
func NewVersionCmd() cliutil.Command {
	c := &VersionCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "version",
		Usage:       "version",
		Description: "Show which version this is; --version does the same",
		Order:       98,
	})
	return c
}

// Handle prints the program's name and version.
func (c *VersionCmd) Handle(args cliutil.HandleArgs) error {
	info := args.UsageArgs().AppInfo
	args.Writer.Printf("%s %s\n", info.ExeName(), valjean.DescribeVersion(string(info.Version())))
	return nil
}
