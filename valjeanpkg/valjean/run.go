package valjean

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/exthost"
	"github.com/newclarity/valjean/migrate"
	"github.com/newclarity/valjean/sitespec"
)

// PlanArgs is what LoadPlan needs.
type PlanArgs struct {
	SiteFiles []string
	Options   *Options
	Config    *Config
	// Throttle, when not empty, replaces media.throttle from config.
	Throttle string
	// Context ends the extensions' work; nil means context.Background().
	Context context.Context
}

// LoadPlan reads every site file, loads each WordPress site and plans the
// conversion, including where every media file will come from.
func LoadPlan(args PlanArgs) (plan *migrate.Plan, err error) {
	var settings migrate.Settings
	var siteDir dt.DirPath
	var fps []dt.Filepath
	var specs []*sitespec.Spec
	var planArgs migrate.PlanArgs
	var pipeline *exthost.Pipeline

	settings, err = args.Config.Settings()
	if err != nil {
		goto end
	}
	if args.Throttle != "" {
		settings.Throttle, err = time.ParseDuration(args.Throttle)
		if err != nil {
			err = NewErr(ErrInvalidThrottle, "throttle", args.Throttle, err)
			goto end
		}
	}
	siteDir, err = args.Options.SiteDir()
	if err != nil {
		err = NewErr(ErrInvalidSiteDir, "site", args.Options.Site, err)
		goto end
	}
	fps, err = parseFilepaths(args.SiteFiles)
	if err != nil {
		goto end
	}
	specs, err = sitespec.LoadAll(fps)
	if err != nil {
		goto end
	}
	for _, spec := range specs {
		err = spec.CheckSources()
		if err != nil {
			goto end
		}
	}
	planArgs = migrate.PlanArgs{SiteDir: siteDir, Specs: specs, Settings: settings, Context: args.Context}
	if args.Options.Extensions != nil {
		pipeline = args.Options.Extensions.Pipeline(args.Config.Extensions.Settings())
		defer pipeline.Close()
		err = pipeline.Err()
		if err != nil {
			goto end
		}
		planArgs.Shortcodes = pipeline
	}
	plan, err = migrate.BuildPlan(planArgs)
	if err != nil {
		goto end
	}
	if pipeline != nil {
		plan.UnknownExtensions = args.Options.Extensions.Unknown(args.Config.Extensions.Settings())
		err = pipeline.Err()
		if err != nil {
			goto end
		}
	}
	err = plan.ResolveMedia()
end:
	return plan, err
}

func parseFilepaths(paths []string) (fps []dt.Filepath, err error) {
	var fp dt.Filepath

	for _, p := range paths {
		fp, err = AbsFilepath(p)
		if err != nil {
			err = NewErr(ErrInvalidPath, "path", p, err)
			goto end
		}
		fps = append(fps, fp)
	}
end:
	return fps, err
}

// ReportPlan prints what a conversion would do. Details such as each rename
// and each missing file print at -v 2.
func ReportPlan(w cliutil.Writer, plan *migrate.Plan) (err error) {
	var count int
	var dirs []string

	for _, sp := range plan.Sites {
		w.Printf("%s (%s)\n", sp.Spec.Key, sourceNames(sp))
		w.Printf("  converted %d, drafts %d, redirected %d, skipped %d, comments %d\n",
			sp.Converted, sp.Drafts, sp.Redirected, sp.Skipped, sp.Comments)
		if sp.Ignored > 0 {
			w.Printf("  ignored %d items of post types not converted\n", sp.Ignored)
			w.Printf("    %s\n", typeCounts(sp.IgnoredTypes))
		}
		if sp.Source.OnlyInDump > 0 || sp.Source.OnlyInWXR > 0 {
			w.Printf("  only in dump %d, only in WXR %d\n", sp.Source.OnlyInDump, sp.Source.OnlyInWXR)
		}
	}
	w.Printf("pages %d, terms %d, redirects %d exact + %d rules\n",
		len(plan.Pages), termCount(plan), len(plan.Redirects.Exact), len(plan.Redirects.Rules))
	reportMedia(w, plan)
	reportPermalinks(w, plan.Permalinks)
	reportMenus(w, plan.Menus)
	reportForms(w, plan)
	reportSidebars(w, plan)
	reportCoverage(w, plan)
	reportExtensions(w, plan)
	reportShortcodes(w, plan)
	reportDroppedBlocks(w, plan)
	if len(plan.Renames) > 0 {
		w.Printf("renamed slugs %d\n", len(plan.Renames))
		for _, r := range plan.Renames {
			w.V2().Printf("  %s %s -> %s\n", r.Site, r.Old, r.New)
		}
	}
	for _, p := range plan.Problems {
		w.Printf("%s: %s\n", problemLabel(p), p.String())
	}
	count, dirs, err = plan.ExistingContent()
	if err != nil {
		goto end
	}
	if count > 0 {
		w.Printf("existing pages %d in %s; convert needs --force to write over them\n", count, strings.Join(dirs, ", "))
	}
end:
	return err
}

func problemLabel(p migrate.Problem) (label string) {
	label = "warning"
	if p.Fatal {
		label = "error"
	}
	return label
}

func sourceNames(sp *migrate.SitePlan) (names string) {
	var parts []string

	if sp.Spec.Sources.Dump != "" {
		parts = append(parts, "dump "+sp.Spec.Sources.Dump)
	}
	if sp.Spec.Sources.WXR != "" {
		parts = append(parts, "WXR "+sp.Spec.Sources.WXR)
	}
	names = strings.Join(parts, ", ")
	return names
}

func termCount(plan *migrate.Plan) (n int) {
	for _, terms := range plan.Terms {
		n += len(terms)
	}
	return n
}

func reportMedia(w cliutil.Writer, plan *migrate.Plan) {
	var states map[string]int
	var names []string
	var parts []string

	if len(plan.Media) == 0 {
		return
	}
	states = map[string]int{}
	for _, ref := range plan.Media {
		states[ref.State]++
		if ref.State == migrate.MediaMissing {
			w.V2().Printf("  missing %s (%s)\n", ref.Path, ref.Reason)
		}
	}
	for name := range states {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		parts = append(parts, name+" "+strconv.Itoa(states[name]))
	}
	w.Printf("media %d: %s\n", len(plan.Media), strings.Join(parts, ", "))
	reportOriginals(w, plan)
}

// reportOriginals lists resized copies that were missing and are replaced by
// the original upload.
func reportOriginals(w cliutil.Writer, plan *migrate.Plan) {
	var n int

	for _, ref := range plan.Media {
		if ref.Use == "" {
			continue
		}
		n++
		w.V2().Printf("  original %s for missing %s\n", ref.Use, ref.Path)
	}
	if n > 0 {
		w.Printf("media: %d missing resized copies replaced by their originals\n", n)
	}
}

// ConvertArgs is what Convert needs.
type ConvertArgs struct {
	PlanArgs
	Context context.Context
	Writer  cliutil.Writer
}

// Convert plans, reports and, unless --dry-run, writes the Hugo site.
func Convert(args ConvertArgs) (err error) {
	var plan *migrate.Plan
	var result *migrate.WriteResult

	plan, err = LoadPlan(args.PlanArgs)
	if err != nil {
		goto end
	}
	err = ReportPlan(args.Writer, plan)
	if err != nil {
		goto end
	}
	if plan.HasFatal() {
		err = NewErr(migrate.ErrPlanHasProblems)
		goto end
	}
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: nothing written\n")
		goto end
	}
	result, err = plan.Write(migrate.WriteArgs{
		Context: args.Context,
		Force:   args.Options.Force(),
		MediaProgress: func(ref *migrate.MediaRef, done, total int) {
			args.Writer.V2().Printf("  media %d/%d %s %s\n", done, total, ref.State, ref.Path)
		},
	})
	if err != nil {
		goto end
	}
	args.Writer.Printf("wrote %d pages, %d term pages, %d date archives, %d other files into %s\n",
		result.Pages, result.Terms, result.Archives, len(result.Files), plan.SiteDir)
	if result.PermalinksAdded {
		args.Writer.Printf("added a permalinks rule to %s\n", plan.Permalinks.ConfigFile)
	}
	if result.MenusAdded {
		args.Writer.Printf("added %d menus to %s\n", len(plan.Menus.Menus), plan.Menus.ConfigFile)
	}
	if result.FormsAdded {
		args.Writer.Printf("added the Web3Forms key to %s\n", plan.HugoForms.ConfigFile)
	}
end:
	err = EndWithConflicts(args.Writer, plan, err)
	return err
}

// EndWithConflicts reports a plan's URL conflicts last, whatever err is.
func EndWithConflicts(w cliutil.Writer, plan *migrate.Plan, err error) (out error) {
	out = err
	if plan == nil {
		goto end
	}
	out = CombineErrs([]error{err, ReportURLConflicts(w, plan)})
end:
	return out
}

// InitArgs is what Init needs.
type InitArgs struct {
	Sources     []string
	OutDir      string
	TablePrefix string
	// Full writes every setting, commented out.
	Full    bool
	Options *Options
	Writer  cliutil.Writer
	Context context.Context
}

// Init drafts one site file per WordPress site found in the sources.
func Init(args InitArgs) (err error) {
	var fps []dt.Filepath
	var outDir dt.DirPath
	var files []*migrate.StarterFile
	var exists bool

	fps, err = parseFilepaths(args.Sources)
	if err != nil {
		goto end
	}
	outDir, err = siteDir(args.OutDir)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", args.OutDir, err)
		goto end
	}
	files, err = migrate.Starters(migrate.StarterArgs{
		Sources:     fps,
		OutDir:      outDir,
		TablePrefix: args.TablePrefix,
		Full:        args.Full,
		Warn: func(format string, a ...any) {
			args.Writer.Printf("warning: %s\n", fmt.Sprintf(format, a...))
		},
		DNS: newDrafter(args).draft,
	})
	if err != nil {
		goto end
	}
	for _, f := range files {
		exists, err = f.Filepath.Exists()
		if err != nil {
			goto end
		}
		if exists && !args.Options.Force() {
			err = NewErr(ErrSiteFileExists, f.Filepath.ErrKV())
			goto end
		}
	}
	for _, f := range files {
		args.Writer.Printf("%s: %d posts, %d pages (%s)\n", f.Filepath, f.Posts, f.Pages, f.Domain)
		if args.Options.DryRun() {
			continue
		}
		err = outDir.MkdirAll(0o755)
		if err != nil {
			goto end
		}
		err = f.Filepath.WriteFile([]byte(f.Text), 0o644)
		if err != nil {
			err = NewErr(ErrWritingSiteFile, f.Filepath.ErrKV(), err)
			goto end
		}
	}
	if len(files) > 0 && !args.Options.DryRun() {
		args.Writer.Printf("Edit the file(s) above, then run: %s check %s\n", ExeName, siteFileNames(files))
	}
	if len(files) > 1 && !args.Options.DryRun() {
		printConvertCommands(args.Writer, files)
	}
end:
	return err
}

// printConvertCommands shows how to convert each site into a Hugo site of
// its own; listing several site files in one convert merges them instead.
func printConvertCommands(w cliutil.Writer, files []*migrate.StarterFile) {
	w.Printf("To convert each site into its own Hugo site:\n")
	for _, f := range files {
		w.Printf("  %s convert --site %s %s\n", ExeName, f.Key, f.Filepath.Base())
	}
	w.Printf("To merge sites into one Hugo site, list their files in one convert.\n")
}

func siteFileNames(files []*migrate.StarterFile) (names string) {
	var parts []string

	for _, f := range files {
		parts = append(parts, string(f.Filepath.Base()))
	}
	names = strings.Join(parts, " ")
	return names
}

// reportPermalinks says how posts get their URLs, and prints the config
// block when the user has to add it.
func reportPermalinks(w cliutil.Writer, h *migrate.HugoPermalinks) {
	switch h.Action {
	case migrate.PermalinksAppend:
		w.Printf("permalinks: %d posts use %s; convert adds it to %s\n", h.Matched, h.Pattern, h.ConfigFile)
	case migrate.PermalinksPresent:
		w.Printf("permalinks: %d posts use %s from %s\n", h.Matched, h.Pattern, h.ConfigFile)
	case migrate.PermalinksManual:
		w.Printf("permalinks: posts keep url: because %s. To drop it, add this to your Hugo config and convert again:\n%s",
			h.Reason, indent(h.Block()))
	default:
		w.V2().Printf("permalinks: posts keep url: because %s\n", h.Reason)
	}
}

// reportMenus says where the WordPress menus go; -v 2 shows the config block
// the user has to add when valjean can't.
func reportMenus(w cliutil.Writer, h *migrate.HugoMenus) {
	if h == nil || len(h.Menus) == 0 {
		return
	}
	switch h.Action {
	case migrate.PermalinksAppend:
		w.Printf("menus: %s; convert adds them to %s\n", menuCounts(h), h.ConfigFile)
	case migrate.PermalinksPresent:
		w.Printf("menus: %s, already in %s\n", menuCounts(h), h.ConfigFile)
	default:
		w.Printf("menus: %s, not added because %s; -v 2 shows them\n", menuCounts(h), h.Reason)
		w.V2().Printf("%s\n", strings.TrimSuffix(indent(h.Block()), "\n"))
	}
}

// reportForms lists the forms with their pages and the address WordPress sent
// their messages to, and says what they still need. The ones that are left out
// are among the warnings.
func reportForms(w cliutil.Writer, plan *migrate.Plan) {
	var n, keyless int
	var to string

	for _, f := range plan.Forms {
		if f.LeftOut == "" && !f.Dropped {
			n++
		}
	}
	if n == 0 {
		return
	}
	w.Printf("forms: %d\n", n)
	for _, f := range plan.Forms {
		if f.LeftOut != "" || f.Dropped {
			continue
		}
		to = "WordPress didn't say where its messages went"
		if len(f.To) > 0 {
			to = "WordPress sent its messages to " + strings.Join(f.To, ", ")
		}
		w.Printf("  %s (%s) on %s; %s\n", f.Name, f.Plugin, strings.Join(f.Pages, ", "), to)
		for _, note := range f.Notes {
			w.Printf("    %s\n", note)
		}
		if !f.HasKey {
			keyless++
		}
	}
	if keyless > 0 {
		w.Printf("  %d of them need a key, or Hugo leaves them out. Get a free one at %s with the address\n"+
			"  that should get the messages, and put it under forms: in the site file.\n", keyless, migrate.FormService)
	}
	switch plan.HugoForms.Action {
	case migrate.PermalinksAppend:
		w.Printf("  convert adds the key to %s\n", plan.HugoForms.ConfigFile)
	case migrate.PermalinksPresent:
		w.Printf("  the key is already in %s\n", plan.HugoForms.ConfigFile)
	case migrate.PermalinksManual:
		w.Printf("  convert can't add the key, because %s. Add these lines to your Hugo config:\n%s",
			plan.HugoForms.Reason, indent(indent(plan.HugoForms.Block())))
	}
}

// reportSidebars says which sidebars convert writes, and how to show them.
func reportSidebars(w cliutil.Writer, plan *migrate.Plan) {
	var parts []string

	for _, sidebar := range plan.Sidebars {
		parts = append(parts, fmt.Sprintf("%s %d", sidebar.Name, len(sidebar.Widgets)))
	}
	if len(parts) == 0 {
		return
	}
	w.Printf("sidebars: %s; convert writes them to %s\n", strings.Join(parts, ", "), migrate.SidebarsPath)
	w.Printf("  To show one, add it to your theme's layout: %s\n", plan.Sidebars[0].Include())
}

func menuCounts(h *migrate.HugoMenus) string {
	var parts []string

	for _, m := range h.Menus {
		parts = append(parts, fmt.Sprintf("%s %d", m.Name, len(m.Links)))
	}
	return strings.Join(parts, ", ")
}

// typeCounts lists post types with how many items each has.
func typeCounts(counts map[string]int) string {
	var parts []string

	for _, name := range slices.Sorted(maps.Keys(counts)) {
		parts = append(parts, fmt.Sprintf("%s %d", name, counts[name]))
	}
	return strings.Join(parts, ", ")
}

func indent(text string) string {
	return "  " + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n  ") + "\n"
}

// reportCoverage summarizes what the old URLs lead to and lists the ones
// nothing answers; -v 2 lists every old URL.
func reportCoverage(w cliutil.Writer, plan *migrate.Plan) {
	var counts map[migrate.URLStatus]int
	var parts []string
	var line string

	counts = plan.CoverageCounts()
	for _, st := range migrate.URLStatuses {
		if counts[st] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", st, counts[st]))
		}
	}
	w.Printf("old URLs %d: %s\n", len(plan.Coverage), strings.Join(parts, ", "))
	for _, u := range plan.Coverage {
		line = fmt.Sprintf("  %s %s %s %s", u.Site, u.Status, u.Kind, u.Path)
		if u.Target != "" {
			line += " -> " + u.Target
		}
		if u.Status == migrate.URLMissing {
			w.Printf("%s\n", line)
			continue
		}
		w.V2().Printf("%s\n", line)
	}
}

// reportShortcodes names the shortcodes left unconverted and how many pages
// use each; -v 2 lists the pages.
func reportShortcodes(w cliutil.Writer, plan *migrate.Plan) {
	var names, parts []string
	var pages map[string]int

	names, pages = plan.ShortcodeSummary()
	if len(names) == 0 {
		return
	}
	for _, name := range names {
		parts = append(parts, fmt.Sprintf("%s %d", name, pages[name]))
	}
	w.Printf("unconverted shortcodes (pages): %s\n", strings.Join(parts, ", "))
	for _, sc := range plan.Shortcodes {
		w.V2().Printf("  [%s] x%d %s %s\n", sc.Name, sc.Uses, sc.Site, sc.Path)
	}
}

// reportDroppedBlocks names the blocks that left nothing to convert and how
// many pages used each; -v 2 lists the pages.
func reportDroppedBlocks(w cliutil.Writer, plan *migrate.Plan) {
	var names, parts []string
	var pages map[string]int

	names, pages = plan.DroppedBlockSummary()
	if len(names) == 0 {
		return
	}
	for _, name := range names {
		parts = append(parts, fmt.Sprintf("%s %d", name, pages[name]))
	}
	w.Printf("blocks left out, which WordPress filled in itself (pages): %s\n", strings.Join(parts, ", "))
	for _, d := range plan.DroppedBlocks {
		w.V2().Printf("  %s x%d %s %s\n", d.Name, d.Uses, d.Site, d.Path)
	}
}

// reportExtensions counts the shortcodes each extension changed, and names the
// extensions the config lists that aren't installed.
func reportExtensions(w cliutil.Writer, plan *migrate.Plan) {
	var parts []string

	for _, name := range slices.Sorted(maps.Keys(plan.Extended)) {
		parts = append(parts, fmt.Sprintf("%s %d", name, plan.Extended[name]))
	}
	if len(parts) > 0 {
		w.Printf("shortcodes changed by extensions: %s\n", strings.Join(parts, ", "))
	}
	for _, name := range plan.UnknownExtensions {
		w.Printf("warning: the config names the extension %s, which is not installed\n", name)
	}
}
