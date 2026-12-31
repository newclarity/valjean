// Package valjean holds the CLI's app info, global options and config.
package valjean

import (
	"runtime/debug"
	"time"

	"github.com/mikeschinkel/go-dt"
	"github.com/mikeschinkel/go-dt/appinfo"
)

const (
	AppName    = "valjean"
	AppDescr   = "Convert WordPress sites to a Hugo site"
	AppSlug    = dt.PathSegment("valjean")
	ConfigSlug = dt.PathSegment("valjean")
	ConfigFile = dt.RelFilepath("config.json")
	ExeName    = dt.Filename("valjean")
	InfoURL    = dt.URL("https://github.com/newclarity/valjean")
)

// Version is set at build time with -ldflags "-X ...valjean.Version=v1.2.3".
var Version = devVersion

// devVersion is the version of a program that wasn't built as a release.
const devVersion = "v0.0.0-dev"

// DescribeVersion is a version for people to read. A program that isn't a
// release says which commit it was built from.
func DescribeVersion(version string) string {
	info, ok := debug.ReadBuildInfo()
	if version != devVersion || !ok {
		return version
	}
	return describeBuild(info)
}

// describeBuild turns what Go records in a program into dev (commit, date).
// Without a commit, as after go install, it is the module's version.
func describeBuild(info *debug.BuildInfo) (s string) {
	var commit, date, changed string
	var at time.Time
	var err error

	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			commit = setting.Value[:min(len(setting.Value), 7)]
		case "vcs.time":
			at, err = time.Parse(time.RFC3339, setting.Value)
			if err == nil {
				date = ", " + at.Local().Format(time.DateOnly)
			}
		case "vcs.modified":
			if setting.Value == "true" {
				changed = ", with changes since"
			}
		}
	}
	switch {
	case commit != "":
		s = "dev (" + commit + date + changed + ")"
	case info.Main.Version != "" && info.Main.Version != "(devel)":
		s = info.Main.Version
	default:
		s = "dev"
	}
	return s
}

// AppInfo describes the app for help output.
func AppInfo() appinfo.AppInfo {
	return appinfo.New(appinfo.Args{
		Name:        AppName,
		Description: AppDescr,
		Version:     dt.Version(Version),
		AppSlug:     AppSlug,
		ConfigSlug:  ConfigSlug,
		ConfigFile:  ConfigFile,
		ExeName:     ExeName,
		InfoURL:     InfoURL,
	})
}
