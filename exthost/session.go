package exthost

import (
	"context"
	"encoding/json/v2"
	"os"

	"github.com/mikeschinkel/go-dt"
	vjext "github.com/newclarity/valjean-ext"
)

// session is one extension ready to answer, however it is delivered.
type session interface {
	// call sends a hook's request. Its error means the extension is unusable;
	// a request that failed is in the reply.
	call(context.Context, vjext.Request) (vjext.Reply, error)
	// run runs a command, connected to the user's streams.
	run(context.Context, vjext.Request, vjext.CommandIO) (vjext.Reply, error)
	close()
}

// open starts an extension. terminal means a command needs the user's own
// terminal.
func (h *Host) open(ctx context.Context, e *Entry, terminal bool) (s session, version int, err error) {
	var proto string
	var p program

	if e.Problem != nil {
		err = e.Problem
		goto end
	}
	if e.Installed == nil {
		s = importSession{ext: e.ext}
		goto end
	}
	proto, version, err = choose(e.Manifest, terminal)
	if err != nil {
		goto end
	}
	p = program{
		name:  e.Manifest.Name,
		path:  h.args.Store.Program(e.Manifest.Name),
		sha:   e.Installed.SHA256,
		env:   grantedEnv(e.Manifest),
		dir:   h.args.Store.programsDir(),
		guard: h.guard,
	}
	if e.Manifest.Needs.Site != "" {
		// Commands get file names the way the user typed them.
		p.dir, err = dt.Getwd()
		if err != nil {
			err = NewErr(ErrStarting, "extension", p.name, err)
			goto end
		}
	}
	if proto == vjext.ExecProtocol {
		s = &execSession{program: p}
		goto end
	}
	s, err = startPlugin(ctx, p)
end:
	return s, version, err
}

// program is an installed program and how to run it.
type program struct {
	name string
	path dt.Filepath
	sha  string
	// env is the whole environment, never nil: a nil one would pass on ours.
	env   []string
	dir   dt.DirPath
	guard *guard
}

// grantedEnv is the variables the user approved that are set.
func grantedEnv(m vjext.Manifest) (env []string) {
	var value string
	var ok bool

	env = []string{}
	for _, need := range m.Needs.Env {
		value, ok = os.LookupEnv(need.Name)
		if ok {
			env = append(env, need.Name+"="+value)
		}
	}
	return env
}

// importSession is an extension compiled in. Its messages go through JSON too,
// so it sees exactly what it would see in a program of its own.
type importSession struct {
	ext vjext.Extension
}

func (s importSession) call(ctx context.Context, req vjext.Request) (reply vjext.Reply, err error) {
	reply, err = s.run(ctx, req, vjext.CommandIO{})
	return reply, err
}

func (s importSession) run(ctx context.Context, req vjext.Request, cio vjext.CommandIO) (reply vjext.Reply, err error) {
	var sent vjext.Request

	err = recode(req, &sent)
	if err != nil {
		goto end
	}
	err = recode(vjext.Answer(ctx, s.ext, sent, cio), &reply)
end:
	if err != nil {
		err = NewErr(ErrInvalidReply, "extension", s.ext.Manifest().Name, err)
	}
	return reply, err
}

func (s importSession) close() {}

func recode(from, to any) (err error) {
	var data []byte

	data, err = json.Marshal(from)
	if err != nil {
		goto end
	}
	err = json.Unmarshal(data, to)
end:
	return err
}
