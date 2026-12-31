package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*DNSImportCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewDNSImportCmd, &DNSCmd{})
}

// DNSImportCmd adds a zone file's records to a site file.
type DNSImportCmd struct {
	*cliutil.CmdBase
	files  []string
	domain string
}

// NewDNSImportCmd builds the dns import command.
func NewDNSImportCmd() cliutil.Command {
	c := &DNSImportCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "import",
		Usage:       "dns import [--domain <domain>] <zone-file> <site.yaml>",
		Description: "Add the records of a zone file, exported from your DNS provider, to the site file",
		Order:       2,
		ArgDefs: []*cliutil.ArgDef{
			{
				Name:     "files",
				Usage:    "Zone file in the standard format (BIND), then the site file to add its records to",
				Required: true,
				Strings:  &c.files,
				MinCount: 2,
				MaxCount: 2,
				Example:  "example.com.zone example.com.yaml",
			},
		},
		FlagSets: []*cliutil.FlagSet{
			{
				Name: "dns-import",
				FlagDefs: []cliutil.FlagDef{
					{Name: "domain", Usage: "Domain the zone file is for, when the site file has several", String: &c.domain, Example: "example.com"},
				},
			},
		},
	})
	return c
}

// Handle runs the command.
func (c *DNSImportCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.ImportDNS(valjean.DNSArgs{
		Context:  args.Context,
		SiteFile: c.files[1],
		ZoneFile: c.files[0],
		Domain:   c.domain,
		Options:  args.OptionsAs[*valjean.Options](),
		Writer:   args.Writer,
	})
}
