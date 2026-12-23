package valjeancmds

import (
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/migrate"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

var _ cliutil.CommandHandler = (*CheckCmd)(nil)

func init() {
	cliutil.RegisterCommand(NewCheckCmd)
}

// CheckCmd plans a conversion and reports it without writing anything.
type CheckCmd struct {
	*cliutil.CmdBase
	siteFiles []string
}

// NewCheckCmd builds the check command.
func NewCheckCmd() cliutil.Command {
	c := &CheckCmd{}
	c.CmdBase = cliutil.NewCmdBase(cliutil.CmdArgs{
		Name:        "check",
		Usage:       "check <site.yaml>...",
		Description: "Report what convert would do: counts, problems, media and renamed slugs",
		Order:       2,
		ArgDefs: []*cliutil.ArgDef{
			{Name: "site-files", Usage: "Site files written by init", Required: true, Strings: &c.siteFiles, Example: "example.com.yaml"},
		},
	})
	return c
}

// Handle plans and reports.
func (c *CheckCmd) Handle(args cliutil.HandleArgs) (err error) {
	var plan *migrate.Plan

	plan, err = valjean.LoadPlan(valjean.PlanArgs{
		SiteFiles: c.siteFiles,
		Context:   args.Context,
		Options:   args.OptionsAs[*valjean.Options](),
		Config:    cliutil.ConfigAs[*valjean.Config](args.Config),
	})
	if err != nil {
		goto end
	}
	err = valjean.ReportPlan(args.Writer, plan)
	if err != nil {
		goto end
	}
	if plan.HasFatal() {
		err = valjean.NewErr(migrate.ErrPlanHasProblems)
	}
	err = valjean.EndWithConflicts(args.Writer, plan, err)
end:
	return err
}
