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
