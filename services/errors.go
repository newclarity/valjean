package services

import (
	"errors"
)

var (
	ErrReadingConfig   = errors.New("reading the services config")
	ErrInvalidConfig   = errors.New("invalid services config")
	ErrMissingKey      = errors.New("the services config lacks a required key")
	ErrInvalidValue    = errors.New("invalid value in the services config")
	ErrUnknownProvider = errors.New("no such provider")
	ErrInvalidList     = errors.New("invalid redirect list")
)

var (
	ErrUnsupported  = errors.New("the provider can't do something the services config asks for")
	ErrOtherRef     = errors.New("the same rule is live under another ref; use the live ref in the services config")
	ErrOtherSite    = errors.New("another site on the same domain has a rule with this ref; use a different ref in the services config")
	ErrPassesLimit  = errors.New("the change would pass a limit of the provider")
	ErrDiffers      = errors.New("what is live differs from the services config")
	ErrApplying     = errors.New("applying a change")
	ErrLiveRedirect = errors.New("a redirect doesn't work on the live site")
)
