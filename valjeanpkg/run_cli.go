// Package valjeanpkg runs the valjean command line.
package valjeanpkg

import (
	"errors"
	"log/slog"

	"github.com/mikeschinkel/go-cfgstore"
	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

// RunCLI runs one command line and returns the process exit code.
func RunCLI(words []string) (code int) {
	var err error
	var runner *cliutil.CmdRunner
	var logger *slog.Logger

	err = cliutil.Initialize()
	if err != nil {
		cliutil.Stderrf("Error: %v\n", err)
		code = cliutil.ExitInitializationError
		goto end
	}
	logger = slog.New(slog.DiscardHandler)
	cfgstore.SetLogger(logger)
	runner = cliutil.NewCmdRunner(cliutil.CmdRunnerArgs{
		AppInfo: valjean.AppInfo(),
		Logger:  logger,
		Config:  valjean.LoadConfig,
		Options: valjean.NewOptions,
	})
	err = runner.Run(words)
	if err != nil && !errors.Is(err, cliutil.ErrOmitUserNotify) {
		cliutil.Stderrf("Error: %v\n", err)
	}
	code = cliutil.ExitCode(err)
end:
	return code
}
