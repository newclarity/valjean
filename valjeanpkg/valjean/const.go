// Package valjean holds the CLI's app info, global options and config.
package valjean

import (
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
var Version = "v0.0.0-dev"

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
