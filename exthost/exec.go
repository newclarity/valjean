package exthost

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean-ext/vjplugin"
)

const (
	// maxStderr is how much of a program's error output a message shows.
	maxStderr = 2 << 10
	// killWait is how long a stopped program gets before it is killed.
	killWait = 2 * time.Second
)

// execSession runs a program once for each call.
type execSession struct {
	program
}

// command prepares a run of the program, once its checksum is right.
func (p program) command(ctx context.Context, verb string) (cmd *exec.Cmd, err error) {
	var sha string

	sha, err = hashFile(p.path)
	if err != nil {
		goto end
	}
	if sha != p.sha {
		err = NewErr(ErrProgramChanged, "extension", p.name)
		goto end
	}
	cmd = exec.CommandContext(ctx, string(p.path), verb)
	cmd.Env = p.env
	cmd.Dir = string(p.dir)
	cmd.WaitDelay = killWait
end:
	return cmd, err
}

func (s *execSession) call(ctx context.Context, req vjext.Request) (reply vjext.Reply, err error) {
	var out []byte

	out, err = s.exchange(ctx, vjext.HookVerb, req)
	if err != nil {
		goto end
	}
	err = json.Unmarshal(out, &reply)
	if err != nil {
		err = NewErr(ErrInvalidReply, "extension", s.name, err)
	}
end:
	return reply, err
}

// exchange runs the program with JSON on its stdin and returns its stdout.
func (s *execSession) exchange(ctx context.Context, verb string, in any) (out []byte, err error) {
	var cmd *exec.Cmd
	var data []byte
	var stdout, stderr limited

	data, err = json.Marshal(in)
	if err != nil {
		err = NewErr(ErrStarting, "extension", s.name, err)
		goto end
	}
	cmd, err = s.command(ctx, verb)
	if err != nil {
		goto end
	}
	stdout.max, stderr.max = vjplugin.MaxMessage, maxStderr
	cmd.Stdin = bytes.NewReader(data)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	s.guard.watch(s)
	err = cmd.Run()
	s.guard.unwatch(s)
	if err != nil && ctx.Err() != nil {
		err = NewErr(ErrCallFailed, "extension", s.name, ctx.Err())
		goto end
	}
	if err != nil {
		err = s.failure(err, stderr.String())
		goto end
	}
	if stdout.over {
		err = NewErr(ErrInvalidReply, "extension", s.name, "reason", "too long")
		goto end
	}
	out = stdout.buf.Bytes()
end:
	return out, err
}

// failure explains a program that ended with an error.
func (s *execSession) failure(cause error, stderr string) (err error) {
	var exit *exec.ExitError

	stderr = strings.TrimSpace(stderr)
	switch {
	case !errors.As(cause, &exit):
		err = NewErr(ErrStarting, "extension", s.name, cause)
	case exit.ExitCode() == vjext.ExitUnsupportedProtocol:
		err = NewErr(ErrUnsupportedVersion, "extension", s.name, "it_said", stderr)
	default:
		err = NewErr(ErrProgramFailed, "extension", s.name, "it_said", stderr, cause)
	}
	return err
}

// run gives the program the user's own streams. The program prints its own
// errors, so the reply says only that it failed.
func (s *execSession) run(ctx context.Context, req vjext.Request, cio vjext.CommandIO) (reply vjext.Reply, err error) {
	var cmd *exec.Cmd
	var data []byte
	var exit *exec.ExitError

	data, err = json.Marshal(req)
	if err != nil {
		err = NewErr(ErrStarting, "extension", s.name, err)
		goto end
	}
	cmd, err = s.command(ctx, vjext.CommandVerb)
	if err != nil {
		goto end
	}
	cmd.Env = append(cmd.Env, vjext.RequestEnv+"="+string(data))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = cio.Stdin, cio.Stdout, cio.Stderr
	// A program with the terminal gets the chance to put it back in order.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	s.guard.foreground.Store(true)
	s.guard.watch(s)
	err = cmd.Run()
	s.guard.unwatch(s)
	s.guard.foreground.Store(false)
	if errors.As(err, &exit) && exit.ExitCode() != vjext.ExitUnsupportedProtocol {
		reply.Error = &vjext.ReplyError{Code: vjext.FailedCode}
		err = nil
		goto end
	}
	if err != nil {
		err = s.failure(err, "")
	}
end:
	return reply, err
}

// close has nothing to stop: a call's context ends its program.
func (s *execSession) close() {}

// limited keeps the start of what a program writes.
type limited struct {
	max  int
	mu   sync.Mutex
	buf  bytes.Buffer
	over bool
}

func (l *limited) Write(p []byte) (n int, err error) {
	var room int

	l.mu.Lock()
	defer l.mu.Unlock()
	n = len(p)
	room = l.max - l.buf.Len()
	if len(p) > room {
		l.over = true
		p = p[:room]
	}
	_, err = l.buf.Write(p)
	return n, err
}

func (l *limited) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}
