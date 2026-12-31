package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*InitCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewInitCmd)
}

// InitCmd drafts a site file for each WordPress site in its sources.
type InitCmd struct {
	*cliutil.CmdBase
	sources     []string
	outDir      string
	tablePrefix string
	full        bool
}

// NewInitCmd builds the init command.
func NewInitCmd() cliutil.Command {
	c := &InitCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "init",
		Usage:       "init [--dir <dir>] [--full] [--table-prefix <prefix>] <export.xml|dump.sql>...",
		Description: "Draft a site file (<domain>.yaml) for each WordPress site in a WXR export and/or mysqldump",
		Order:       1,
		ArgDefs: []*cliutil.ArgDef{
			{
				Name:     "sources",
				Usage:    "WXR exports (.xml) and database dumps (.sql, or compressed as .gz, .zip or .tar.gz); files for the same site are combined",
				Required: true,
				Strings:  &c.sources,
				Example:  "export.xml",
			},
		},
		FlagSets: []*cliutil.FlagSet{
			{
				Name: "init",
				FlagDefs: []cliutil.FlagDef{
					{Name: "dir", Shortcut: 'd', Usage: "Directory to write site files into", DefaultString: ".", String: &c.outDir},
					{Name: "full", Usage: "Write every setting, with the ones most sites don't need commented out", Bool: &c.full},
					{Name: "table-prefix", Usage: "Table prefix in the dump, when it holds more than one WordPress install", String: &c.tablePrefix},
				},
			},
		},
		Examples: []cliutil.Example{
			{Descr: "Start from a WXR export", Cmd: "valjean init export.xml"},
			{Descr: "Start from a WXR export and a database dump of the same site", Cmd: "valjean init export.xml db.sql"},
			{Descr: "Write every setting a site file can have, not only the ones to start with", Cmd: "valjean init --full export.xml"},
		},
	})
	return c
}

// Handle drafts the site files.
func (c *InitCmd) Handle(args cliutil.HandleArgs) error {
	return valjean.Init(valjean.InitArgs{
		Sources:     c.sources,
		OutDir:      c.outDir,
		TablePrefix: c.tablePrefix,
		Full:        c.full,
		Options:     args.OptionsAs[*valjean.Options](),
		Writer:      args.Writer,
		Context:     args.Context,
	})
}
