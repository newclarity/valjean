package wpsrc

import (
	"errors"
)

var (
	ErrReadingWXR        = errors.New("reading WXR export")
	ErrDecodingWXR       = errors.New("decoding WXR export")
	ErrReadingDump       = errors.New("reading database dump")
	ErrParsingDump       = errors.New("parsing database dump")
	ErrNoSQLFile         = errors.New("the archive holds no .sql file")
	ErrManySQLFiles      = errors.New("the archive holds several .sql files; unpack it and give the one with your WordPress tables")
	ErrNoTablePrefix     = errors.New("no WordPress tables found in dump")
	ErrManyTablePrefixes = errors.New("several WordPress table prefixes found in dump; set table_prefix")
	ErrTableNotInDump    = errors.New("table not found in dump")
	ErrNoSources         = errors.New("neither a WXR export nor a database dump was given")
)
