package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
)

func init() {
	cliutil.RegisterCommand(NewDNSCmd)
}

// DNSCmd groups the commands for the dns part of a site file.
type DNSCmd struct {
	*cliutil.CmdBase
}

// NewDNSCmd builds the dns command.
func NewDNSCmd() cliutil.Command {
	c := &DNSCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "dns",
		Usage:       "dns <check|import|update>",
		Description: "Check and fill in the DNS records in a site file",
		Order:       6,
	})
	return c
}
