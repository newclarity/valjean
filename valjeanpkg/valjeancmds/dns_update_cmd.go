package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*DNSUpdateCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewDNSUpdateCmd, &DNSCmd{})
}

// DNSUpdateCmd downloads the newest pages about hosts and email providers.
type DNSUpdateCmd struct {
	*cliutil.CmdBase
}

// NewDNSUpdateCmd builds the dns update command.
func NewDNSUpdateCmd() cliutil.Command {
	c := &DNSUpdateCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "update",
		Usage:       "dns update",
		Description: "Download the newest pages about web hosts and email providers, and show which records changed",
		Order:       3,
	})
	return c
}

// Handle runs the command.
func (c *DNSUpdateCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.UpdateDNSPages(valjean.DNSArgs{
		Context: args.Context,
		Options: args.OptionsAs[*valjean.Options](),
		Writer:  args.Writer,
	})
}
