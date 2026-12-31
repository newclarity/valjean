// Package valjeanpkg runs the valjean command line.
package valjeanpkg

import (
	"errors"
	"log/slog"

	"github.com/mikeschinkel/go-cfgstore"
	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt/appinfo"
	"github.com/newclarity/valjean/exthost"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
	"github.com/newclarity/valjean/valjeanpkg/valjeancmds"
)

// RunCLI runs one command line and returns the process exit code.
func RunCLI(words []string) (code int) {
	return Run(RunArgs{Words: words, AppInfo: valjean.AppInfo()})
}

// RunArgs is what a program built on valjean needs to run.
type RunArgs struct {
	// Words is the command line without the program's name.
	Words   []string
	AppInfo appinfo.AppInfo
	// Reserved are top-level commands the program adds with
	// cliutil.RegisterCommand, which extensions then can't use.
	Reserved []string
}

// Run runs one command line of valjean, or of a program that adds to it, and
// returns the process exit code. Call it once per process.
func Run(args RunArgs) (code int) {
	var err error
	var runner *cliutil.CmdRunner
	var logger *slog.Logger
	var extensions *exthost.Host

	if len(args.Words) == 1 && args.Words[0] == "--version" {
		args.Words = []string{"version"}
	}
	err = cliutil.Initialize()
	if err != nil {
		cliutil.Stderrf("Error: %v\n", err)
		code = cliutil.ExitInitializationError
		goto end
	}
	logger = slog.New(slog.DiscardHandler)
	cfgstore.SetLogger(logger)
	extensions = valjean.NewExtensions(string(args.AppInfo.Version()), args.Reserved...)
	defer extensions.Close()
	for _, e := range extensions.Entries() {
		if e.Problem != nil {
			cliutil.Stderrf("Warning: the extension %s can't be used: %v\n", e.Manifest.Name, e.Problem)
		}
	}
	valjeancmds.RegisterExtensions(extensions)
	runner = cliutil.NewCmdRunner(cliutil.CmdRunnerArgs{
		AppInfo: args.AppInfo,
		Logger:  logger,
		Config:  valjean.LoadConfig,
		Options: Options(extensions),
	})
	err = runner.Run(args.Words)
	if err != nil && !errors.Is(err, cliutil.ErrOmitUserNotify) {
		cliutil.Stderrf("Error: %v\n", err)
	}
	code = cliutil.ExitCode(err)
end:
	return code
}

// Options builds each run's options, with the extensions in them.
func Options(extensions *exthost.Host) cliutil.OptionsFunc {
	return func() cliutil.Options {
		opts := valjean.NewOptions().(*valjean.Options)
		opts.Extensions = extensions
		return opts
	}
}
