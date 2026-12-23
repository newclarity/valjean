package exthost

import (
	"context"

	vjext "github.com/newclarity/valjean-ext"
)

// RunCommand runs an extension's command. ErrCommandFailed means the command
// has already told the user what went wrong.
func (h *Host) RunCommand(ctx context.Context, e *Entry, cmd vjext.Command, req vjext.CommandRequest, cio vjext.CommandIO) (err error) {
	var reply vjext.Reply

	if e.Manifest.Needs.Site == "" {
		req.SiteDir = ""
	}
	if e.Installed == nil {
		// Without a program of its own, an interrupt ends it as usual.
		reply, err = importSession{ext: e.ext}.run(ctx, vjext.Request{Command: &req}, cio)
		goto end
	}
	err = h.guard.call(ctx, func(ctx context.Context) (err error) {
		var s session
		var version int

		s, version, err = h.open(ctx, e, cmd.Terminal)
		if err != nil {
			return err
		}
		reply, err = s.run(ctx, vjext.Request{Protocol: version, Command: &req}, cio)
		s.close()
		return err
	})
end:
	if err == nil && reply.Error != nil {
		err = commandError(reply.Error)
	}
	return err
}

func commandError(e *vjext.ReplyError) (err error) {
	err = ErrCommandFailed
	if e.Message != "" {
		err = extensionError(e.Message)
	}
	return err
}
