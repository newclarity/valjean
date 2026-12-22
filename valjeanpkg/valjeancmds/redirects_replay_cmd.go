package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*RedirectsReplayCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewRedirectsReplayCmd, &RedirectsCmd{})
}

// RedirectsReplayCmd follows a file of old URLs through the redirect list.
type RedirectsReplayCmd struct {
	*cliutil.CmdBase
	redirectsFlags
	urls      string
	oldColumn string
	newColumn string
}

// NewRedirectsReplayCmd builds the redirects replay command.
func NewRedirectsReplayCmd() cliutil.Command {
	c := &RedirectsReplayCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "replay",
		Usage:       "redirects replay --urls <file.tsv> [--public <dir>] [--list <file>] [<site.yaml>...]",
		Description: "Fail when any old URL in a file does not land where the file says",
		Order:       3,
		ArgDefs:     c.argDefs(),
		FlagSets: []*cliutil.FlagSet{
			{Name: "redirects-replay", FlagDefs: append(c.flagDefs(),
				cliutil.FlagDef{Name: "urls", Usage: "TSV file of old URLs and where each should land", Required: true, String: &c.urls, Example: "old-urls.tsv"},
				cliutil.FlagDef{Name: "old", Usage: "Column holding the old URL or path", DefaultString: "old", String: &c.oldColumn},
				cliutil.FlagDef{Name: "new", Usage: "Column holding the expected path or URL", DefaultString: "new", String: &c.newColumn},
			)},
		},
	})
	return c
}

// Handle follows a file of old URLs through the redirect list.
func (c *RedirectsReplayCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.ReplayRedirects(valjean.ReplayArgs{
		RedirectsArgs: c.args(args),
		URLs:          c.urls,
		Old:           c.oldColumn,
		New:           c.newColumn,
	})
}
