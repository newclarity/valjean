package oldurls

import (
	"errors"
)

var (
	ErrReadingBuild = errors.New("reading the Hugo build")
	ErrEmptyBuild   = errors.New("the Hugo build has no index.html; run hugo first")
)

var (
	ErrInvalidRule        = errors.New("invalid redirect rule")
	ErrInvalidSkipPattern = errors.New("invalid skip pattern")
)

var (
	ErrInvalidList   = errors.New("invalid redirect list")
	ErrStaleList     = errors.New("the redirect list is out of date")
	ErrReplayMisses  = errors.New("old URLs do not land where they should")
	ErrNothingReplay = errors.New("there are no old URLs to replay")
)
