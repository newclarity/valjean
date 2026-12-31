package providers

import (
	"errors"
)

var (
	ErrPage          = errors.New("a provider page breaks a rule")
	ErrOneFile       = errors.New("a pull request with a provider page may change that one page and nothing else")
	ErrDomainChanged = errors.New("an existing provider's domain can't change in a pull request")
	ErrImitates      = errors.New("the name or domain is too close to an existing provider's")
	ErrSource        = errors.New("reading a page of the provider's documentation")
	ErrNotInSources  = errors.New("the provider's documentation doesn't have this value")
	ErrGit           = errors.New("running git")
)
