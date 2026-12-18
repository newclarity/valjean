package valjean

import (
	"strings"

	"github.com/mikeschinkel/go-dt"
)

// absFilepath makes a command-line file path absolute, expanding a leading ~.
// Only a ~ path goes through Expand: go-dt v0.7.2's Expand drops the last
// segment of a path that starts with "..".
func absFilepath(p string) (fp dt.Filepath, err error) {
	fp, err = dt.ParseFilepath(p)
	if err != nil {
		goto end
	}
	if strings.HasPrefix(p, "~") {
		fp, err = fp.Expand()
		goto end
	}
	fp, err = fp.Abs()
end:
	return fp, err
}

// absDirPath is absFilepath for a directory; "" means the current directory.
func absDirPath(p string) (dir dt.DirPath, err error) {
	if p == "" {
		p = "."
	}
	dir, err = dt.ParseDirPath(p)
	if err != nil {
		goto end
	}
	if strings.HasPrefix(p, "~") {
		dir, err = dir.Expand()
		goto end
	}
	dir, err = dir.Abs()
end:
	return dir, err
}
