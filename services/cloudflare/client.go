package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/newclarity/valjean/services"
)

const baseURL = "https://api.cloudflare.com/client/v4"

// API sends one request to Cloudflare and decodes its result. It is an
// interface so a test can stand in for the network.
type API interface {
	Call(ctx context.Context, method, path string, in, out any) (Page, error)
}

// Page says where the rest of a list of results is.
type Page struct {
	Page       int `json:"page"`
	TotalPages int `json:"total_pages"`
	Cursors    struct {
		After string `json:"after"`
	} `json:"cursors"`
}

var _ API = (*client)(nil)

// client is an API over HTTP.
type client struct {
	http  *http.Client
	token string
	// wait is the first pause after Cloudflare says it's busy; each further
	// one is twice as long.
	wait time.Duration
}

const (
	maxTries = 7
	// maxWait is the longest pause Cloudflare may ask for before giving up. A
	// used-up hourly allowance asks for far more.
	maxWait = time.Minute
)

// envelope is what every response comes in.
type envelope struct {
	Success    bool            `json:"success"`
	Errors     []apiError      `json:"errors"`
	Result     json.RawMessage `json:"result"`
	ResultInfo Page            `json:"result_info"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// tokenCodes are the errors Cloudflare gives for a bad token, sometimes with
// a status other than 401 or 403.
var tokenCodes = []int{6003, 6111, 9106, 9109, 10000}

// Call sends a request, again when Cloudflare says it's busy, as it does
// while another list update is running.
func (c *client) Call(ctx context.Context, method, path string, in, out any) (page Page, err error) {
	var body []byte
	var status int
	var env envelope
	var wait, asked time.Duration

	if in != nil {
		body, err = json.Marshal(in)
		if err != nil {
			err = NewErr(ErrRequest, "request", method+" "+path, err)
			goto end
		}
	}
	wait = c.wait
	for try := 1; ; try++ {
		status, asked, env, err = c.send(ctx, method, path, body)
		if err != nil {
			err = NewErr(ErrRequest, "request", method+" "+path, err)
			goto end
		}
		if status != http.StatusTooManyRequests {
			break
		}
		if try == maxTries || asked > maxWait {
			err = NewErr(ErrRateLimited, "request", method+" "+path, "errors", env.messages())
			goto end
		}
		err = services.Sleep(ctx, max(wait, asked))
		if err != nil {
			goto end
		}
		wait *= 2
	}
	err = env.failure(status, method, path)
	if err != nil {
		goto end
	}
	page = env.ResultInfo
	if out == nil || len(env.Result) == 0 {
		goto end
	}
	err = json.Unmarshal(env.Result, out)
	if err != nil {
		err = NewErr(ErrRequest, "request", method+" "+path, err)
	}
end:
	return page, err
}

func (c *client) send(ctx context.Context, method, path string, body []byte) (status int, asked time.Duration, env envelope, err error) {
	var req *http.Request
	var resp *http.Response
	var data []byte
	var seconds int

	req, err = http.NewRequestWithContext(ctx, method, baseURL+path, bytes.NewReader(body))
	if err != nil {
		goto end
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err = c.http.Do(req)
	if err != nil {
		goto end
	}
	data, err = io.ReadAll(resp.Body)
	err = CombineErrs([]error{err, resp.Body.Close()})
	if err != nil {
		goto end
	}
	status = resp.StatusCode
	if resp.Header.Get("Retry-After") != "" {
		seconds, err = strconv.Atoi(resp.Header.Get("Retry-After"))
		if err != nil {
			// It may also be a date. The usual wait will do.
			err = nil
		}
		asked = time.Duration(seconds) * time.Second
	}
	if len(data) == 0 {
		env.Success = status < 300
		goto end
	}
	err = json.Unmarshal(data, &env)
	if err != nil && status >= 300 {
		// An error page from something other than the API.
		env = envelope{}
		err = nil
	}
end:
	return status, asked, env, err
}

// failure returns the error a response stands for, or nil.
func (e envelope) failure(status int, method, path string) (err error) {
	var request string

	request = method + " " + path
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden || slices.ContainsFunc(e.Errors, isTokenError):
		err = NewErr(ErrUnauthorized, "request", request, "needs", permission(method, path), "status", status, "errors", e.messages())
	case status == http.StatusNotFound:
		err = NewErr(ErrRequest, ErrNotFound, "request", request, "errors", e.messages())
	case status >= 300 || !e.Success:
		err = NewErr(ErrRequest, "request", request, "status", status, "errors", e.messages())
	}
	return err
}

func isTokenError(e apiError) bool {
	return slices.Contains(tokenCodes, e.Code)
}

func (e envelope) messages() (s string) {
	var parts []string

	for _, ae := range e.Errors {
		parts = append(parts, strconv.Itoa(ae.Code)+" "+ae.Message)
	}
	s = strings.Join(parts, "; ")
	if s == "" {
		s = "none given"
	}
	return s
}

// The token permissions, as the dashboard names them.
const (
	zoneRead    = "Zone > Zone > Read"
	zoneEdit    = "Zone > Zone > Edit"
	dnsEdit     = "Zone > DNS > Edit"
	singlesEdit = "Zone > Single Redirect > Edit"
	listsEdit   = "Account > Account Filter Lists > Edit"
	bulkEdit    = "Account > Bulk URL Redirects > Edit"
)

// permission names the token permission a request needs.
func permission(method, path string) (name string) {
	switch {
	case strings.HasPrefix(path, "/accounts/") && strings.Contains(path, "/rules/lists"):
		name = listsEdit
	case strings.HasPrefix(path, "/accounts/"):
		name = bulkEdit
	case strings.Contains(path, "/rulesets"):
		name = singlesEdit
	case strings.Contains(path, "/dns_records"):
		name = dnsEdit
	case method == http.MethodPost:
		name = zoneEdit
	default:
		name = zoneRead
	}
	return name
}

// getAll reads every page of a list of results, whether Cloudflare numbers
// the pages or gives a cursor to the next.
func getAll[T any](ctx context.Context, api API, path string, query url.Values) (all []T, err error) {
	var results []T
	var page Page

	for {
		results = nil
		page, err = api.Call(ctx, http.MethodGet, path+"?"+query.Encode(), nil, &results)
		if err != nil {
			goto end
		}
		all = append(all, results...)
		switch {
		case page.Cursors.After != "" && page.Cursors.After != query.Get("cursor"):
			query.Set("cursor", page.Cursors.After)
		case page.Cursors.After == "" && page.Page < page.TotalPages:
			query.Set("page", strconv.Itoa(page.Page+1))
		default:
			goto end
		}
	}
end:
	return all, err
}
