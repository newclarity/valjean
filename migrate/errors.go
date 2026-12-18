package migrate

import (
	"errors"
)

var (
	ErrExistingContent     = errors.New("the output directories already hold pages")
	ErrPlanHasProblems     = errors.New("the conversion has problems that must be fixed first")
	ErrWritingFile         = errors.New("writing file")
	ErrCopyingMedia        = errors.New("copying media file")
	ErrEncodingJSON        = errors.New("encoding JSON")
	ErrReadingRedirectFile = errors.New("reading redirect file")
	ErrRedirectFileColumns = errors.New("redirect file lacks the named columns")
)

var (
	ErrNoHomeURL         = errors.New("source names no home URL, so its site is unknown")
	ErrTwoSourcesOneSite = errors.New("two sources of the same kind for one site")
	ErrReadingSource     = errors.New("reading source file")
)

var ErrInvalidRule = errors.New("invalid redirect rule")

var (
	ErrInvalidDomains     = errors.New("site domains do not make a valid pattern")
	ErrInvalidUploadsPath = errors.New("uploads paths do not make a valid pattern")
)

var (
	ErrReadingHugoConfig = errors.New("reading the Hugo config")
	ErrWritingHugoConfig = errors.New("adding permalinks to the Hugo config")
)
