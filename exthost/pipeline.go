package exthost

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean/migrate"
)

// callTimeout is how long an extension may take over one shortcode.
const callTimeout = time.Minute

// Settings are a site's choices about extensions. They can turn one off and
// put them in order; they can't install one.
type Settings struct {
	// Enabled turns extensions on and off by name. One not listed is on.
	Enabled map[string]bool
	// Order lists the extensions that go first, in order.
	Order []string
}

// Unknown lists the extensions the settings name that aren't there, which may
// mean someone else's site needs one.
func (h *Host) Unknown(s Settings) (names []string) {
	names = slices.Clone(s.Order)
	for name, on := range s.Enabled {
		if on {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	return slices.DeleteFunc(names, func(name string) bool { return h.Find(name) != nil })
}

// Off reports whether the settings turn an extension off.
func (s Settings) Off(name string) bool {
	on, listed := s.Enabled[name]
	return listed && !on
}

// Pipeline runs shortcodes through the extensions that convert them. It starts
// each extension at the first shortcode that needs it.
type Pipeline struct {
	host   *Host
	stages []*stage
	err    error
}

var _ migrate.ShortcodePipeline = (*Pipeline)(nil)

type stage struct {
	entry   *Entry
	session session
	version int
}

// Pipeline returns the site's shortcode converters. Close it when done. An
// extension that can't be used is an error, because leaving it out would
// change the pages without a word; the settings can turn it off.
func (h *Host) Pipeline(s Settings) (p *Pipeline) {
	p = &Pipeline{host: h, err: h.args.StoreErr}
	for _, e := range h.entries {
		if s.Off(e.Manifest.Name) || len(e.Manifest.Shortcodes) == 0 {
			continue
		}
		if e.Problem != nil && p.err == nil {
			p.err = e.Problem
		}
		p.stages = append(p.stages, &stage{entry: e})
	}
	slices.SortStableFunc(p.stages, func(a, b *stage) int {
		return s.rank(a.entry.Manifest.Name) - s.rank(b.entry.Manifest.Name)
	})
	return p
}

func (s Settings) rank(name string) (n int) {
	n = slices.Index(s.Order, name)
	if n < 0 {
		n = len(s.Order)
	}
	return n
}

// Handles reports whether an extension converts a shortcode.
func (p *Pipeline) Handles(name string) bool {
	return p.err == nil && slices.ContainsFunc(p.stages, func(s *stage) bool { return s.handles(name) })
}

func (s *stage) handles(name string) bool {
	return slices.Contains(s.entry.Manifest.Shortcodes, name)
}

// Convert sends a shortcode through every extension that converts it, each
// seeing what the ones before it made. After an extension stops working,
// Convert does nothing more and Err returns the reason.
func (p *Pipeline) Convert(ctx context.Context, req vjext.ShortcodeRequest) (out migrate.ShortcodeOutput, errs []error) {
	var resp vjext.ShortcodeResponse
	var failed error

	for _, s := range p.stages {
		if p.err != nil {
			break
		}
		if !s.handles(req.Name) {
			continue
		}
		resp, failed, p.err = p.convert(ctx, s, req)
		if failed != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.entry.Manifest.Name, failed))
		}
		if !resp.Changed || resp.Output == "" {
			continue
		}
		req.Output, req.Format = resp.Output, resp.Format
		req.ChangedBy = append(slices.Clone(req.ChangedBy), s.entry.Manifest.Name)
	}
	out = migrate.ShortcodeOutput{Output: req.Output, Format: req.Format, ChangedBy: req.ChangedBy}
	return out, errs
}

// convert is one stage. failed is about this shortcode, err about the
// extension.
func (p *Pipeline) convert(ctx context.Context, s *stage, req vjext.ShortcodeRequest) (resp vjext.ShortcodeResponse, failed, err error) {
	var reply vjext.Reply

	err = p.host.guard.call(ctx, func(ctx context.Context) (err error) {
		var cancel context.CancelFunc

		if s.session == nil {
			s.session, s.version, err = p.host.open(ctx, s.entry, false)
			if err != nil {
				s.session = nil
				return err
			}
		}
		ctx, cancel = context.WithTimeout(ctx, callTimeout)
		defer cancel()
		reply, err = s.session.call(ctx, vjext.Request{Protocol: s.version, Shortcode: &req})
		return err
	})
	switch {
	case err != nil:
	case reply.Error != nil:
		failed = replyError(reply.Error)
	case reply.Shortcode == nil:
		failed = NewErr(ErrInvalidReply, "reason", "it has neither a shortcode nor an error")
	default:
		resp = *reply.Shortcode
		if resp.Format == "" {
			resp.Format = vjext.MarkdownFormat
		}
		if resp.Changed && resp.Format != vjext.MarkdownFormat && resp.Format != vjext.HTMLFormat {
			failed = NewErr(ErrInvalidReply, "format", resp.Format)
			resp = vjext.ShortcodeResponse{}
		}
	}
	return resp, failed, err
}

// Err returns why an extension stopped working. The pages converted since then
// lack its work, so they shouldn't be written.
func (p *Pipeline) Err() error {
	return p.err
}

// Close stops the extensions the pipeline started.
func (p *Pipeline) Close() {
	for _, s := range p.stages {
		if s.session != nil {
			s.session.close()
			s.session = nil
		}
	}
}

// replyError is an extension's own message, on one line.
func replyError(e *vjext.ReplyError) error {
	var text string

	text = strings.Join(strings.Fields(e.Message), " ")
	if text == "" {
		text = e.Code
	}
	return extensionError(text)
}

// extensionError is an error in an extension's own words.
type extensionError string

func (e extensionError) Error() string {
	return string(e)
}
