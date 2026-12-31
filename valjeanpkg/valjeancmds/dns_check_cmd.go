package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*DNSCheckCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewDNSCheckCmd, &DNSCmd{})
}

// DNSCheckCmd checks a site file's DNS records.
type DNSCheckCmd struct {
	*cliutil.CmdBase
	siteFile string
}

// NewDNSCheckCmd builds the dns check command.
func NewDNSCheckCmd() cliutil.Command {
	c := &DNSCheckCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "check",
		Usage:       "dns check <site.yaml>",
		Description: "List the records the site file stands for, and report mistakes and what is missing; change nothing",
		Order:       1,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "site-file", Usage: "Site file with a dns part", Required: true, String: &c.siteFile, Example: "example.com.yaml"},
		},
	})
	return c
}

// Handle runs the command.
func (c *DNSCheckCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.CheckDNS(valjean.DNSArgs{
		Context:  args.Context,
		SiteFile: c.siteFile,
		Options:  args.OptionsAs[*valjean.Options](),
		Writer:   args.Writer,
	})
}
