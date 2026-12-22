package services

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// Checker requests redirects from the live site.
type Checker struct {
	// HTTPClient must not follow redirects; see NewChecker.
	HTTPClient *http.Client
	// Tries and Wait allow for changes that take a while to reach every data
	// center.
	Tries int
	Wait  time.Duration
}

// NewChecker makes a Checker that allows a change a minute to arrive.
func NewChecker() *Checker {
	return &Checker{
		HTTPClient: &http.Client{
			Timeout:       20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		Tries: 13,
		Wait:  5 * time.Second,
	}
}

// Check requests every live_check in the config and fails unless each gets
// the 301 it should.
func (ch *Checker) Check(ctx context.Context, cfg *Config) error {
	var errs []error
	var err error

	for _, r := range cfg.liveChecks() {
		err = ch.checkOne(ctx, r)
		if err != nil {
			errs = append(errs, err)
		}
	}
	return CombineErrs(errs)
}

// liveChecks lists the full URLs to request and where each should go.
func (c *Config) liveChecks() (checks []Redirect) {
	var r Redirect
	var err error

	if c.BulkRedirects != nil {
		for _, pattern := range c.BulkRedirects.LiveChecks {
			r, err = c.BulkRedirects.firstMatch(pattern)
			if err != nil {
				// Load has already failed for a pattern that matches nothing.
				continue
			}
			checks = append(checks, Redirect{Source: c.URL(r.Source), Target: c.URL(r.Target)})
		}
	}
	for _, w := range c.WildcardRedirects {
		if w.LiveCheck != "" {
			checks = append(checks, Redirect{Source: c.URL(w.LiveCheck), Target: c.URL(w.Target)})
		}
	}
	return checks
}

func (ch *Checker) checkOne(ctx context.Context, r Redirect) (err error) {
	var got string

	for try := range ch.Tries {
		if try > 0 {
			err = Sleep(ctx, ch.Wait)
			if err != nil {
				goto end
			}
		}
		got, err = ch.request(ctx, r.Source)
		if err == nil && got == "301 "+r.Target {
			goto end
		}
	}
	if err != nil {
		err = NewErr(ErrLiveRedirect, "url", r.Source, "want", "301 "+r.Target, err)
		goto end
	}
	err = NewErr(ErrLiveRedirect, "url", r.Source, "want", "301 "+r.Target, "got", got)
end:
	return err
}

// request returns a URL's status and where it redirects.
func (ch *Checker) request(ctx context.Context, url string) (got string, err error) {
	var req *http.Request
	var resp *http.Response

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		goto end
	}
	resp, err = ch.HTTPClient.Do(req)
	if err != nil {
		goto end
	}
	got = strconv.Itoa(resp.StatusCode)
	if resp.Header.Get("Location") != "" {
		got += " " + resp.Header.Get("Location")
	}
	err = resp.Body.Close()
end:
	return got, err
}

// Sleep waits, or returns the context's error if that ends first.
func Sleep(ctx context.Context, d time.Duration) (err error) {
	select {
	case <-ctx.Done():
		err = ctx.Err()
	case <-time.After(d):
	}
	return err
}
