package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
)

func init() {
	cliutil.RegisterCommand(NewConflictsCmd)
}

// ConflictsCmd groups the commands for posts that had the same URL.
type ConflictsCmd struct {
	*cliutil.CmdBase
}

// NewConflictsCmd builds the conflicts command.
func NewConflictsCmd() cliutil.Command {
	c := &ConflictsCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "conflicts",
		Usage:       "conflicts <apply>",
		Description: "Settle posts that had the same URL as another post, from the file check writes",
		Order:       4,
	})
	return c
}
