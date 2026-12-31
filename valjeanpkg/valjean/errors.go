package valjean

import (
	"errors"
)

var (
	ErrInvalidConfig  = errors.New("invalid valjean config")
	ErrInvalidSize    = errors.New("invalid size")
	ErrInvalidSiteDir = errors.New("invalid --site directory")
)

var (
	ErrInvalidThrottle = errors.New("invalid --throttle duration")
	ErrInvalidPath     = errors.New("invalid path")
	ErrSiteFileExists  = errors.New("site file already exists; pass --force to overwrite it")
	ErrWritingSiteFile = errors.New("writing site file")
)

var (
	ErrReadingRedirects = errors.New("reading redirects.json; valjean convert writes it")
	ErrReadingURLs      = errors.New("reading old URLs")
	ErrNoSuchColumn     = errors.New("the file's header row lacks the column")
	ErrReadingList      = errors.New("reading the redirect list; valjean redirects build writes it")
	ErrWritingList      = errors.New("writing the redirect list")
	ErrUnknownHost      = errors.New("no site file lists this host, so its post IDs are unknown")
)

var (
	ErrWritingConflicts = errors.New("writing the URL conflicts file")
	ErrReadingConflicts = errors.New("reading the URL conflicts file; valjean check writes it")
	ErrConflictsInvalid = errors.New("the URL conflicts file's choices make the site file invalid")
	ErrNotSiteFile      = errors.New("not a site file: its top level is not a mapping")
)

var (
	ErrAuthorName = errors.New("an author needs a name; pass --name")
)

var (
	ErrNoDNS            = errors.New("the site file has no dns section; valjean init drafts one, and valjean dns import makes one")
	ErrWhichDomain      = errors.New("the site file has several domains; pass --domain")
	ErrImporting        = errors.New("adding records to the site file")
	ErrUpdatingPages    = errors.New("updating the provider pages")
	ErrReadingPages     = errors.New("reading the downloaded provider pages; valjean dns update replaces them")
	ErrNeedsNewerPages  = errors.New("the newest provider pages need a newer version of Valjean")
	ErrDownloadingPages = errors.New("downloading the provider pages")
)
