package providers

import (
	"context"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/newclarity/valjean/services/dns"
)

// maxSource is the most of a documentation page that is read.
const maxSource = 8 << 20

// errOffDomain stops a source that sends the reader to another site.
var errOffDomain = errors.New("it redirects off the provider's domain")

// errPrivate stops a source whose name leads into a private network.
var errPrivate = errors.New("its address isn't a public one")

// NewClient makes an HTTP client that reaches only public addresses, because
// a contributed page chooses what it reads.
func NewClient() *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) (err error) {
			var ap netip.AddrPort

			ap, err = netip.ParseAddrPort(address)
			if err != nil {
				goto end
			}
			if !ap.Addr().Unmap().IsGlobalUnicast() || ap.Addr().Unmap().IsPrivate() || ap.Port() != 443 {
				err = errPrivate
			}
		end:
			return err
		},
	}
	return &http.Client{
		Timeout:   time.Minute,
		Transport: &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 10 * time.Second},
	}
}

// CheckSources fails unless every value in a page's records is in the
// provider's own documentation, at the addresses under sources.
func CheckSources(ctx context.Context, client *http.Client, page *dns.Page) error {
	var errs []error
	var all []string
	var text string
	var err error

	for _, source := range page.Sources {
		text, err = readSource(ctx, client, page, source)
		if err != nil {
			errs = append(errs, NewErr(ErrSource, "page", page.Path(), "source", source, err))
			continue
		}
		all = append(all, text)
	}
	text = strings.Join(all, "\n")
	for _, r := range page.Records {
		if !mentions(text, r.Value) {
			errs = append(errs, NewErr(ErrNotInSources, "page", page.Path(), "name", r.Name, "type", r.Type, "value", r.Value))
		}
	}
	return CombineErrs(errs)
}

func readSource(ctx context.Context, client *http.Client, page *dns.Page, source string) (text string, err error) {
	var req *http.Request
	var resp *http.Response
	var limited http.Client
	var data []byte

	limited = *client
	limited.CheckRedirect = func(req *http.Request, via []*http.Request) (err error) {
		if !onDomain(req.URL.String(), page.Domain) || len(via) > 5 {
			err = errOffDomain
		}
		return err
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		goto end
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; valjean provider check)")
	req.Header.Set("Accept", "text/html,text/plain;q=0.9")
	req.Header.Set("Accept-Language", "en")
	resp, err = limited.Do(req)
	if err != nil {
		goto end
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, maxSource))
	err = CombineErrs([]error{err, resp.Body.Close()})
	if err == nil && resp.StatusCode != http.StatusOK {
		err = NewErr(ErrSource, "status", resp.StatusCode)
	}
	text = plainText(string(data))
end:
	return text, err
}

var (
	// reInline are tags inside a word or value, such as those that color code.
	reInline = regexp.MustCompile(`(?i)</?(a|b|code|em|font|i|kbd|mark|samp|span|strong|u|var|wbr)(\s[^>]*)?/?>`)
	reMarkup = regexp.MustCompile(`(?s)<!--.*?-->|<[A-Za-z/!][^>]*>`)
)

// plainText is what a page says, on one line in lowercase.
func plainText(page string) (text string) {
	text = html.UnescapeString(reMarkup.ReplaceAllString(reInline.ReplaceAllString(page, ""), " "))
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

// mentions reports whether documentation has a value, as a whole and not as
// part of a longer one. What stands for {account} differs between providers.
func mentions(text, value string) (found bool) {
	var at, from int
	var before, after string

	value = strings.ToLower(value)
	if strings.Contains(value, "{account}") {
		_, value, _ = strings.Cut(value, "{account}")
		return value != "" && strings.Contains(text, value)
	}
	for !found {
		at = strings.Index(text[from:], value)
		if at < 0 {
			break
		}
		at += from
		from = at + len(value)
		before, after = text[:at], text[from:]
		found = !endsInHost(before) && !startsInHost(after)
	}
	return found
}

const hostLetters = "abcdefghijklmnopqrstuvwxyz0123456789-:"

// endsInHost reports whether text runs on into the value after it.
func endsInHost(before string) bool {
	return before != "" && strings.Contains(hostLetters+".", before[len(before)-1:])
}

// startsInHost reports whether the value runs on into the text after it. A
// dot at the end of a sentence doesn't count.
func startsInHost(after string) bool {
	switch {
	case after == "":
		return false
	case after[0] == '.':
		return len(after) > 1 && strings.Contains(hostLetters, after[1:2])
	}
	return strings.Contains(hostLetters, after[:1])
}
