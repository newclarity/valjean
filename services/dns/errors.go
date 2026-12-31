package dns

import (
	"errors"
)

var (
	ErrInvalidPage   = errors.New("invalid provider page")
	ErrInvalidDomain = errors.New("dns lists a name that isn't a whole domain")
	ErrMistakes      = errors.New("the dns section has mistakes")
	ErrZoneFile      = errors.New("reading the zone file")
	ErrLookup        = errors.New("looking up the domain's current DNS")
	ErrUnreachable   = errors.New("no nameserver answered")
	ErrNotConfirmed  = errors.New("the nameservers don't give a record as the site file has it")
)
