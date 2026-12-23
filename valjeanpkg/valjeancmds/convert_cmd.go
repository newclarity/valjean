package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*ConvertCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewConvertCmd)
}

// ConvertCmd writes the Hugo site.
type ConvertCmd struct {
	*cliutil.CmdBase
	siteFiles []string
	throttle  string
}

// NewConvertCmd builds the convert command.
func NewConvertCmd() cliutil.Command {
	c := &ConvertCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "convert",
		Usage:       "convert [--throttle <duration>] <site.yaml>...",
		Description: "Convert one or more WordPress sites into the Hugo site",
		Order:       3,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "site-files", Usage: "Site files written by init", Required: true, Strings: &c.siteFiles, Example: "example.com.yaml"},
		},
		FlagSets: []*cliutil.FlagSet{
			{
				Name: "convert",
				FlagDefs: []cliutil.FlagDef{
					{Name: "throttle", Usage: "Pause between media downloads, such as 2s; default media.throttle in config", String: &c.throttle, Example: "2s"},
				},
			},
		},
	})
	return c
}

// Handle converts.
func (c *ConvertCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.Convert(valjean.ConvertArgs{
		PlanArgs: valjean.PlanArgs{
			SiteFiles: c.siteFiles,
			Context:   args.Context,
			Options:   args.OptionsAs[*valjean.Options](),
			Config:    cliutil.ConfigAs[*valjean.Config](args.Config),
			Throttle:  c.throttle,
		},
		Context: args.Context,
		Writer:  args.Writer,
	})
}
