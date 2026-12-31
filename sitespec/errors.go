package sitespec

import (
	"errors"
)

var (
	ErrReadingSiteFile     = errors.New("reading site file")
	ErrParsingSiteFile     = errors.New("parsing site file")
	ErrWritingSiteFile     = errors.New("writing site file")
	ErrDuplicateKey        = errors.New("two site files use the same key")
	ErrDuplicateDNS        = errors.New("two site files have a dns section for the same domain; keep it in one of them")
	ErrInvalidKey          = errors.New("key must be lowercase letters, digits and dashes")
	ErrNoDomains           = errors.New("domains must list at least one host name")
	ErrNoSources           = errors.New("sources must name a wxr file, a dump file, or both")
	ErrInvalidTaxonomy     = errors.New("invalid taxonomy name")
	ErrInvalidMetaField    = errors.New("invalid front matter field for meta key")
	ErrInvalidTermTarget   = errors.New("invalid term target; use slug or taxonomy:slug")
	ErrInvalidMenu         = errors.New("invalid menu name; use one that no other menu has, of lowercase letters, digits, dashes and underscores, or [] to drop the menu")
	ErrInvalidForm         = errors.New("invalid form setting; use {key: \"\"} with a key, or [] to drop the form")
	ErrInvalidFormKey      = errors.New("invalid Web3Forms key; copy it as it is in the e-mail from web3forms.com")
	ErrInvalidAction       = errors.New("invalid item action; use skip, draft or redirect")
	ErrRedirectNeedsTo     = errors.New("redirect action needs to")
	ErrItemNeedsPath       = errors.New("item needs a path or an id")
	ErrEmptyItem           = errors.New("item changes nothing")
	ErrInvalidRule         = errors.New("invalid redirect rule")
	ErrInvalidRedirectFile = errors.New("redirect file needs a path")
	ErrInvalidURLFile      = errors.New("old_urls file needs a path")
	ErrInvalidSkip         = errors.New("invalid skip pattern")
	ErrInvalidTermPages    = errors.New("term_pages must map a Hugo taxonomy to a path that starts with /")
)
