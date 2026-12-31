package services

import (
	"errors"
)

var (
	ErrMissingKey      = errors.New("the site file lacks a required key")
	ErrInvalidValue    = errors.New("invalid value in the site file's services")
	ErrUnknownProvider = errors.New("no such provider")
	ErrInvalidList     = errors.New("invalid redirect list")
)

var (
	ErrUnsupported  = errors.New("the provider can't do something the site file asks for")
	ErrOtherRef     = errors.New("the same rule is live under another ref; use the live ref in the site file")
	ErrOtherSite    = errors.New("another site on the same domain has a rule with this ref; use a different ref in the site file")
	ErrPassesLimit  = errors.New("the change would pass a limit of the provider")
	ErrDiffers      = errors.New("what is live differs from the site file")
	ErrApplying     = errors.New("applying a change")
	ErrNotSwitched  = errors.New("the domain's nameservers are not Cloudflare's yet")
	ErrLiveRedirect = errors.New("a redirect doesn't work on the live site")
)
