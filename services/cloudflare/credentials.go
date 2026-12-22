package cloudflare

import (
	"os"
	"runtime"
	"strings"

	"github.com/mikeschinkel/go-dt"
)

const (
	tokenVar   = "CLOUDFLARE_API_TOKEN"
	accountVar = "CLOUDFLARE_ACCOUNT_ID"
	tokenFile  = "cloudflare.env"
)

// credentials say who is asking. The account is only needed when the token
// sees the same domain in several.
type credentials struct {
	token   string
	account string
}

// loadCredentials takes each value from the environment, or else from
// cloudflare.env in the settings folder.
func loadCredentials(settingsDir string) (c credentials, err error) {
	var values map[string]string

	c = credentials{token: os.Getenv(tokenVar), account: os.Getenv(accountVar)}
	if c.token != "" {
		goto end
	}
	if settingsDir == "" {
		err = NewErr(ErrNoToken)
		goto end
	}
	values, err = readTokenFile(settingsDir)
	if err != nil {
		goto end
	}
	c.token = values[tokenVar]
	if c.account == "" {
		c.account = values[accountVar]
	}
end:
	return c, err
}

// readTokenFile reads the KEY=value lines of cloudflare.env, which only its
// owner may be able to read.
func readTokenFile(settingsDir string) (values map[string]string, err error) {
	var fp dt.Filepath
	var info os.FileInfo
	var data []byte
	var exists, ok bool
	var key, value string

	fp, err = tokenFilepath(settingsDir)
	if err != nil {
		goto end
	}
	exists, err = fp.Exists()
	if err != nil {
		err = NewErr(ErrReadingToken, fp.ErrKV(), err)
		goto end
	}
	if !exists {
		err = NewErr(ErrNoToken, fp.ErrKV())
		goto end
	}
	info, err = fp.Stat()
	if err != nil {
		err = NewErr(ErrReadingToken, fp.ErrKV(), err)
		goto end
	}
	// Windows doesn't keep this in the file's mode.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		err = NewErr(ErrTokenFileOpen, fp.ErrKV())
		goto end
	}
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingToken, fp.ErrKV(), err)
		goto end
	}
	values = map[string]string{}
	for line := range strings.Lines(string(data)) {
		key, value, ok = strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			values[strings.TrimPrefix(key, "export ")] = strings.Trim(value, `"'`)
		}
	}
	if values[tokenVar] == "" {
		err = NewErr(ErrNoToken, fp.ErrKV())
	}
end:
	return values, err
}

// tokenFilepath is cloudflare.env in $XDG_CONFIG_HOME or ~/.config.
func tokenFilepath(settingsDir string) (fp dt.Filepath, err error) {
	var dir dt.DirPath

	dir = dt.DirPath(os.Getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		dir, err = dt.UserHomeDir()
		if err != nil {
			err = NewErr(ErrReadingToken, err)
			goto end
		}
		dir = dt.DirPathJoin(dir, ".config")
	}
	fp = dt.FilepathJoin3(dir, settingsDir, tokenFile)
end:
	return fp, err
}
