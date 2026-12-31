package valjean

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/services"
	"github.com/newclarity/valjean/services/cloudflare"
	"github.com/newclarity/valjean/services/dns"
	"github.com/newclarity/valjean/sitespec"
)

// ServicesArgs is what the services commands need.
type ServicesArgs struct {
	Context  context.Context
	SiteFile string
	Options  *Options
	Writer   cliutil.Writer
}

// servicesPlan is a config with what it takes to make it live.
type servicesPlan struct {
	*services.Plan
	spec     *sitespec.Spec
	catalog  *dns.Catalog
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

// CheckServices fails when what is live differs from the site file, or when
// the site doesn't answer as it should. It prints nothing when all is well.
func CheckServices(args ServicesArgs) (err error) {
	var plan *servicesPlan
	var waiting []string

	plan, err = loadServicesPlan(args)
	if err != nil {
		goto end
	}
	if len(plan.Changes) > 0 {
		plan.print(args.Writer)
		err = NewErr(services.ErrDiffers, plan.cfg.Filepath.ErrKV(), "changes", len(plan.Changes))
		goto end
	}
	err = plan.confirm(args)
	if err != nil {
		goto end
	}
	waiting = plan.waiting()
	if len(waiting) > 0 {
		plan.printSwitch(args.Writer, waiting)
		err = NewErr(services.ErrNotSwitched, "domains", strings.Join(waiting, ", "))
		goto end
	}
	err = services.NewChecker().Check(args.Context, plan.cfg)
end:
	return err
}

// ApplyServices makes what is live match the site file and confirms it. For a
// domain that uses Cloudflare already it then requests the live checks from
// the site; for another it says how to switch. With --dry-run it only prints
// the plan.
func ApplyServices(args ServicesArgs) (err error) {
	var plan *servicesPlan
	var waiting []string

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
		plan.explainToken(args.Writer, err)
		goto end
	}
	err = plan.confirm(args)
	if err != nil {
		goto end
	}
	waiting = plan.waiting()
	if len(waiting) == 0 {
		err = services.NewChecker().Check(args.Context, plan.cfg)
		goto end
	}
	err = plan.checkBeforeSwitch(args, waiting)
	if err != nil {
		args.Writer.Printf("Settle these before you switch nameservers.\n")
		goto end
	}
	plan.printSwitch(args.Writer, waiting)
end:
	return err
}

func loadServicesPlan(args ServicesArgs) (plan *servicesPlan, err error) {
	plan = &servicesPlan{}
	plan.spec, plan.catalog, err = loadSiteFile(args.SiteFile)
	if err != nil {
		goto end
	}
	plan.cfg, err = services.Setup(services.SetupArgs{
		Filepath: plan.spec.Filepath,
		Config:   plan.spec.Services,
		Sections: plan.spec.DNS,
		Hosts:    plan.spec.Domains,
		Catalog:  plan.catalog,
	})
	if err != nil {
		goto end
	}
	plan.provider, err = services.OpenDNSProvider(plan.cfg, nil)
	if err != nil {
		goto end
	}
	plan.Plan, err = services.MakePlan(args.Context, plan.cfg, plan.provider)
	if err != nil {
		plan.explainToken(args.Writer, err)
	}
end:
	return plan, err
}

// explainToken lists what the token needs when an error is about the token.
func (p *servicesPlan) explainToken(w cliutil.Writer, err error) {
	if !errors.Is(err, cloudflare.ErrNoToken) && !errors.Is(err, cloudflare.ErrUnauthorized) {
		return
	}
	w.Printf("For this site file, the Cloudflare API token needs:\n")
	for _, need := range p.provider.Permissions(p.cfg) {
		w.Printf("  %s (%s)\n", need.Name, need.For)
	}
	w.Printf("Save it as CLOUDFLARE_API_TOKEN=... in ~/.config/%s/cloudflare.env; see \"The Cloudflare API token\" in the README.\n", p.cfg.ConfigDir)
}

// confirm asks Cloudflare's nameservers for every record. A network that
// blocks such questions is no reason to fail.
func (p *servicesPlan) confirm(args ServicesArgs) (err error) {
	var status map[string]services.DomainStatus

	status = p.provider.Status()
	for _, setup := range p.cfg.Zones {
		if len(setup.Wants) == 0 {
			continue
		}
		err = dns.Default.Confirm(args.Context, status[setup.Domain].Nameservers, setup)
		if errors.Is(err, dns.ErrUnreachable) {
			args.Writer.Printf("warning: couldn't ask Cloudflare's nameservers about %s, so its records are unconfirmed: %v\n", setup.Domain, err)
			err = nil
		}
		if err != nil {
			goto end
		}
	}
end:
	return err
}

// waiting lists the domains that don't use Cloudflare's nameservers yet.
func (p *servicesPlan) waiting() (domains []string) {
	for domain, status := range p.provider.Status() {
		if !status.Active {
			domains = append(domains, domain)
		}
	}
	slices.Sort(domains)
	return domains
}

// checkBeforeSwitch runs dns check on each domain that is about to switch,
// because a record that is missing then stops working.
func (p *servicesPlan) checkBeforeSwitch(args ServicesArgs, waiting []string) error {
	var errs []error

	for _, domain := range waiting {
		if p.spec.DNS[domain] != nil {
			errs = append(errs, checkDomain(args.Context, args.Writer, p.spec, domain, p.catalog, false))
		}
	}
	return CombineErrs(errs)
}

// printSwitch says how to make the domains use Cloudflare.
func (p *servicesPlan) printSwitch(w cliutil.Writer, waiting []string) {
	for _, domain := range waiting {
		w.Printf("\n%s doesn't use Cloudflare's nameservers yet, so visitors see no change.\n", domain)
		for _, setup := range p.cfg.Zones {
			if setup.Domain == domain && setup.Email != nil && setup.Email.BeforeSwitching != "" {
				w.Printf("Before you switch: %s\n", setup.Email.BeforeSwitching)
			}
		}
		w.Printf("To switch, enter these at your registrar in place of the current nameservers:\n")
		for _, ns := range p.provider.Status()[domain].Nameservers {
			w.Printf("  %s\n", ns)
		}
	}
	w.Printf("Cloudflare can take up to a day to notice. Then run: %s services check %s\n", ExeName, p.cfg.Filepath.Base())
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
	if len(p.Alone) == 0 {
		return
	}
	w.Printf("left alone, because the site file doesn't have them:\n")
	for _, r := range p.Alone {
		w.Printf("  %s %s\n", r.Key, r.Record.Content())
	}
}

func orNone(s string) string {
	if s == "" {
		s = "(none)"
	}
	return s
}
