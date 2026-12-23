package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*ConflictsApplyCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewConflictsApplyCmd, &ConflictsCmd{})
}

// ConflictsApplyCmd copies the reviewed URL conflicts into the site files.
type ConflictsApplyCmd struct {
	*cliutil.CmdBase
	siteFiles []string
}

// NewConflictsApplyCmd builds the conflicts apply command.
func NewConflictsApplyCmd() cliutil.Command {
	c := &ConflictsApplyCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "apply",
		Usage:       "conflicts apply <site.yaml>...",
		Description: "Copy the titles, URLs and actions in <site>.url-conflicts.json into the site file",
		Order:       1,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "site-files", Usage: "Site files whose conflicts files to apply", Required: true, Strings: &c.siteFiles, Example: "example.com.yaml"},
		},
	})
	return c
}

// Handle applies the conflicts files.
func (c *ConflictsApplyCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.ApplyConflicts(valjean.ApplyConflictsArgs{
		SiteFiles: c.siteFiles,
		Writer:    args.Writer,
	})
}
