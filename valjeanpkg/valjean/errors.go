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
	ErrAuthorName = errors.New("an author needs a name; pass --name")
)
