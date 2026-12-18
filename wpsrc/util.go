package wpsrc

import (
	"net/url"
	"strings"
)

// pathOfURL returns the path of a URL, or the value itself when it is a
// relative upload_path such as "images".
func pathOfURL(value string) (urlPath string) {
	var u *url.URL
	var err error

	urlPath = strings.TrimSpace(value)
	if !strings.Contains(urlPath, "://") {
		goto end
	}
	u, err = url.Parse(urlPath)
	if err != nil {
		goto end
	}
	urlPath = u.Path
end:
	return urlPath
}

// ensureSlashes gives a URL path one leading and one trailing slash.
func ensureSlashes(urlPath string) string {
	return "/" + strings.Trim(urlPath, "/") + "/"
}

// baseOrDefault returns an archive base as one bare segment.
func baseOrDefault(base, def string) (out string) {
	out = strings.Trim(strings.TrimSpace(base), "/")
	if out != "" {
		goto end
	}
	out = def
end:
	return out
}
