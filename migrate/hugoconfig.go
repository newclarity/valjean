package migrate

import (
	"strings"

	"github.com/mikeschinkel/go-dt"
)

// findHugoConfig finds the Hugo config file valjean may add a block to and
// reads it, or says why there is none.
func (plan *Plan) findHugoConfig() (name, text, reason string, err error) {
	var exists bool
	var data []byte
	var fp dt.Filepath

	exists, err = dt.DirPathJoin(plan.SiteDir, "config").Exists()
	if err != nil {
		goto end
	}
	if exists {
		reason = "the site keeps its Hugo config in a config/ folder"
		goto end
	}
	for _, n := range hugoConfigNames {
		fp = plan.file(n)
		exists, err = fp.Exists()
		if err != nil {
			goto end
		}
		if exists {
			name = n
			break
		}
	}
	if name == "" {
		reason = "no Hugo config file found"
		goto end
	}
	if strings.HasSuffix(name, ".json") {
		reason = name + " is JSON, which valjean does not edit"
		goto end
	}
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingHugoConfig, fp.ErrKV(), err)
		goto end
	}
	text = string(data)
end:
	return name, text, reason, err
}

// appendHugoConfig adds a block to the end of the Hugo config file.
func (plan *Plan) appendHugoConfig(name, block string) (err error) {
	var fp dt.Filepath
	var data []byte

	fp = plan.file(name)
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingHugoConfig, fp.ErrKV(), err)
		goto end
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	data = append(data, "\n"+block...)
	err = fp.WriteFile(data, 0o644)
	if err != nil {
		err = NewErr(ErrWritingHugoConfig, fp.ErrKV(), err)
	}
end:
	return err
}
