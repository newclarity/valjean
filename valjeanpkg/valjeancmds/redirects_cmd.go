package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

func init() {
	cliutil.RegisterCommand(NewRedirectsCmd)
}

// RedirectsCmd groups the commands for the list of old-URL redirects.
type RedirectsCmd struct {
	*cliutil.CmdBase
}

// NewRedirectsCmd builds the redirects command.
func NewRedirectsCmd() cliutil.Command {
	c := &RedirectsCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "redirects",
		Usage:       "redirects <build|check|replay>",
		Description: "Build and test a list of 301 redirects for the old URLs, from the site Hugo built",
		Order:       5,
	})
	return c
}

// redirectsFlags are the flags and arguments every redirects command takes.
type redirectsFlags struct {
	siteFiles []string
	public    string
	list      string
}

func (f *redirectsFlags) argDefs() []*cliutil.ArgDef {
	return []*cliutil.ArgDef{
		{Name: "site-files", Usage: "Site files, for their redirects settings", Strings: &f.siteFiles, Example: "example.com.yaml"},
	}
}

func (f *redirectsFlags) flagDefs() []cliutil.FlagDef {
	return []cliutil.FlagDef{
		{Name: "public", Usage: "Folder Hugo built the site into; default paths.public in config", String: &f.public, Example: "public"},
		{Name: "list", Usage: "Redirect list file; default paths.redirect_list in config", String: &f.list, Example: "redirects.tsv"},
	}
}

func (f *redirectsFlags) args(args cliutil.HandleArgs) valjean.RedirectsArgs {
	return valjean.RedirectsArgs{
		SiteFiles: f.siteFiles,
		Public:    f.public,
		List:      f.list,
		Options:   args.OptionsAs[*valjean.Options](),
		Config:    cliutil.ConfigAs[*valjean.Config](args.Config),
		Writer:    args.Writer,
	}
}
