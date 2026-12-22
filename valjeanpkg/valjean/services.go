package valjean

import (
	"context"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/services"
)

// ServicesArgs is what the services commands need.
type ServicesArgs struct {
	Context context.Context
	// ConfigFile is the services config.
	ConfigFile string
	Options    *Options
	Writer     cliutil.Writer
}

// servicesPlan is a config with what it takes to make it live.
type servicesPlan struct {
	*services.Plan
	cfg      *services.Config
	provider services.Provider
}

// PlanServices prints what ApplyServices would change.
func PlanServices(args ServicesArgs) (err error) {
	var plan *servicesPlan

	plan, err = loadServicesPlan(args)
	if err != nil {
		goto end
	}
	plan.print(args.Writer)
end:
	return err
}

// CheckServices fails when what is live differs from the config. It prints
// nothing when they match.
func CheckServices(args ServicesArgs) (err error) {
	var plan *servicesPlan

	plan, err = loadServicesPlan(args)
	if err != nil || len(plan.Changes) == 0 {
		goto end
	}
	plan.print(args.Writer)
	err = NewErr(services.ErrDiffers, plan.cfg.Filepath.ErrKV(), "changes", len(plan.Changes))
end:
	return err
}

// ApplyServices makes what is live match the config, then requests the
// config's live checks from the site. With --dry-run it only prints the plan.
func ApplyServices(args ServicesArgs) (err error) {
	var plan *servicesPlan

	plan, err = loadServicesPlan(args)
	if err != nil {
		goto end
	}
	if args.Options.DryRun() {
		plan.print(args.Writer)
		args.Writer.Printf("dry run: nothing changed\n")
		goto end
	}
	if len(plan.Changes) == 0 {
		args.Writer.Printf("nothing to change\n")
	}
	err = plan.Apply(args.Context, plan.provider, func(c services.Change) {
		args.Writer.Printf("done: %s\n", c)
	})
	if err != nil {
		goto end
	}
	err = services.NewChecker().Check(args.Context, plan.cfg)
end:
	return err
}

func loadServicesPlan(args ServicesArgs) (plan *servicesPlan, err error) {
	var fp dt.Filepath

	plan = &servicesPlan{}
	fp, err = absFilepath(args.ConfigFile)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", args.ConfigFile, err)
		goto end
	}
	plan.cfg, err = services.Load(fp)
	if err != nil {
		goto end
	}
	plan.provider, err = services.OpenDNSProvider(plan.cfg, nil)
	if err != nil {
		goto end
	}
	plan.Plan, err = services.MakePlan(args.Context, plan.cfg, plan.provider)
end:
	return plan, err
}

func (p *servicesPlan) print(w cliutil.Writer) {
	var lines []string

	if len(p.Changes) == 0 {
		w.Printf("nothing to change\n")
	}
	for _, c := range p.Changes {
		w.Printf("%s\n", c)
		if c.Action == services.Update {
			for _, d := range c.Fields {
				w.Printf("  %s: %s\n    live: %s\n", d.Name, orNone(d.Want), orNone(d.Live))
			}
		}
		lines = nil
		for _, d := range c.Items {
			lines = append(lines, d.String())
		}
		printSome(w, lines)
	}
}

func orNone(s string) string {
	if s == "" {
		s = "(none)"
	}
	return s
}
