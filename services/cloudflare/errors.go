package cloudflare

import (
	"errors"
)

var (
	ErrInvalidSettings = errors.New("invalid cloudflare settings in the site file")
	ErrInvalidListName = errors.New("a Cloudflare list name takes only letters, digits and _, at most 50 of them")
	ErrNoToken         = errors.New("no Cloudflare API token; save it in the token file, or set CLOUDFLARE_API_TOKEN")
	ErrReadingToken    = errors.New("reading the Cloudflare API token")
	ErrTokenFileOpen   = errors.New("other users of this computer can read the token file; run chmod 600 on it")
)

var (
	ErrRequest       = errors.New("a Cloudflare API request failed")
	ErrUnauthorized  = errors.New("the Cloudflare API token is invalid or lacks a permission")
	ErrRateLimited   = errors.New("Cloudflare is refusing requests for now; try again later")
	ErrNotFound      = errors.New("not found")
	ErrNoZone        = errors.New("the token sees no zone for the domain; add the domain to Cloudflare, or give the token access to it")
	ErrWhichAccount  = errors.New("can't tell which Cloudflare account to add the domain to; set CLOUDFLARE_ACCOUNT_ID")
	ErrManyZones     = errors.New("several accounts have a zone for the domain; set CLOUDFLARE_ACCOUNT_ID")
	ErrWrongListKind = errors.New("the list is not a redirect list")
	ErrListUpdate    = errors.New("Cloudflare could not update the redirect list")
	ErrListPending   = errors.New("Cloudflare is still updating the redirect list; check again later")
	ErrNotRead       = errors.New("Apply needs what Live reads first")
)
