package services

import (
	"regexp"
	"strings"

	"github.com/mikeschinkel/go-dt"
)

// Redirect sends one old path, matched exactly, to a path or full URL.
type Redirect struct {
	Source string
	Target string
}

const listHeader = "source\ttarget"

// load reads the redirect list and checks that each live check picks one.
func (b *BulkRedirects) load(dir dt.DirPath) (err error) {
	var fp dt.Filepath
	var data []byte

	fp = dt.Filepath(b.File)
	if !fp.IsAbs() {
		fp = dt.FilepathJoin(dir, b.File)
	}
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrInvalidList, fp.ErrKV(), err)
		goto end
	}
	b.Redirects, err = parseRedirects(string(data))
	if err != nil {
		err = WithErr(err, fp.ErrKV())
		goto end
	}
	for _, pattern := range b.LiveChecks {
		_, err = b.firstMatch(pattern)
		if err != nil {
			goto end
		}
	}
end:
	return err
}

// parseRedirects reads tab-separated old paths and targets below a header.
// An empty list is an error, since applying it would delete every redirect.
func parseRedirects(text string) (redirects []Redirect, err error) {
	var fields []string
	var seen map[string]bool
	var reason string

	seen = map[string]bool{}
	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if i == 0 {
			if line != listHeader {
				err = NewErr(ErrInvalidList, "line", 1, "reason", "the header must be source and target, separated by a tab")
				goto end
			}
			continue
		}
		fields = strings.Split(line, "\t")
		reason = ""
		switch {
		case len(fields) != 2:
			reason = "want an old path, a tab and a target"
		case !rePath.MatchString(fields[0]):
			reason = fields[0] + " is not a plain path that starts with /"
		case !reTarget.MatchString(fields[1]):
			reason = fields[1] + " is not a path or a full URL"
		case fields[0] == fields[1]:
			reason = fields[0] + " redirects to itself"
		case seen[fields[0]]:
			reason = fields[0] + " is listed twice"
		}
		if reason != "" {
			err = NewErr(ErrInvalidList, "line", i+1, "reason", reason)
			goto end
		}
		seen[fields[0]] = true
		redirects = append(redirects, Redirect{Source: fields[0], Target: fields[1]})
	}
	if len(redirects) == 0 {
		err = NewErr(ErrInvalidList, "reason", "it has no redirects")
	}
end:
	return redirects, err
}

// firstMatch returns the first redirect whose old path matches a live check.
func (b *BulkRedirects) firstMatch(pattern string) (r Redirect, err error) {
	var re *regexp.Regexp

	re, err = regexp.Compile(pattern)
	if err != nil {
		err = NewErr(ErrInvalidValue, "key", "bulk_redirects.live_checks", "value", pattern, err)
		goto end
	}
	for _, r = range b.Redirects {
		if re.MatchString(r.Source) {
			goto end
		}
	}
	r = Redirect{}
	err = invalid("bulk_redirects.live_checks", pattern, "it matches no old path in the redirect list")
end:
	return r, err
}
