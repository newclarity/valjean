package exthost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/hashicorp/go-hclog"
	plugin "github.com/hashicorp/go-plugin"
	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean-ext/vjplugin"
	"google.golang.org/grpc"
)

// startTimeout is long because an operating system may scan a program the
// first time it runs.
const startTimeout = 30 * time.Second

// pluginSession is a program that stays running.
type pluginSession struct {
	program
	client *plugin.Client
	conn   *grpc.ClientConn
	stderr *limited
}

// startPlugin starts a program with go-plugin's protections: its checksum is
// checked, the connection is encrypted with keys made for this run, and it
// gets none of Valjean's environment.
func startPlugin(ctx context.Context, p program) (_ session, err error) {
	var s *pluginSession
	var sum []byte
	var protocol plugin.ClientProtocol
	var raw any
	var cmd *exec.Cmd

	s = &pluginSession{program: p, stderr: &limited{max: maxStderr}}
	sum, err = hex.DecodeString(p.sha)
	if err != nil {
		err = NewErr(ErrProgramChanged, "extension", p.name, err)
		goto end
	}
	cmd = exec.Command(string(p.path))
	cmd.Env = p.env
	cmd.Dir = string(p.dir)
	s.client = plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig:  vjplugin.Handshake,
		VersionedPlugins: map[int]plugin.PluginSet{vjext.PluginVersion1: {vjplugin.PluginName: connector{}}},
		Cmd:              cmd,
		SecureConfig:     &plugin.SecureConfig{Checksum: sum, Hash: sha256.New()},
		AllowedProtocols: []plugin.Protocol{plugin.ProtocolGRPC},
		AutoMTLS:         true,
		SkipHostEnv:      true,
		StartTimeout:     startTimeout,
		// What Go itself prints as a program crashes, and what the program
		// writes to os.Stderr, which go-plugin sends over the connection.
		Stderr:     s.stderr,
		SyncStderr: s.stderr,
		Logger:     hclog.NewNullLogger(),
	})
	p.guard.watch(s)
	protocol, err = s.client.Client()
	if err != nil {
		goto end
	}
	raw, err = protocol.Dispense(vjplugin.PluginName)
	if err != nil {
		goto end
	}
	s.conn = raw.(*grpc.ClientConn)
	err = ctx.Err()
end:
	if errors.Is(err, plugin.ErrChecksumsDoNotMatch) {
		err = NewErr(ErrProgramChanged, "extension", p.name)
	}
	if err != nil {
		err = s.failure(ErrStarting, err)
	}
	return s, err
}

// failure stops the program, which is no use any more, and adds what it
// printed to the error.
func (s *pluginSession) failure(sentinel, cause error) (err error) {
	var said string

	if s.client != nil {
		// Once it has stopped, all of its output is there.
		s.close()
		said = strings.TrimSpace(s.stderr.String())
	}
	if said != "" {
		err = NewErr(sentinel, "extension", s.name, "it_said", said, cause)
		goto end
	}
	err = NewErr(sentinel, "extension", s.name, cause)
end:
	if errors.Is(cause, ErrProgramChanged) {
		err = cause
	}
	return err
}

// connector hands out the connection to a started plugin.
type connector struct {
	plugin.NetRPCUnsupportedPlugin
}

// GRPCServer is the extension's side, which vjplugin.Serve has.
func (connector) GRPCServer(*plugin.GRPCBroker, *grpc.Server) error {
	return ErrStarting
}

// GRPCClient returns the connection.
func (connector) GRPCClient(_ context.Context, _ *plugin.GRPCBroker, conn *grpc.ClientConn) (any, error) {
	return conn, nil
}

func (s *pluginSession) call(ctx context.Context, req vjext.Request) (reply vjext.Reply, err error) {
	var in *vjplugin.Envelope
	var out vjplugin.Envelope

	in, err = envelope(req)
	if err != nil {
		goto end
	}
	err = s.conn.Invoke(ctx, vjplugin.CallMethod, in, &out)
	if err != nil {
		goto end
	}
	err = json.Unmarshal(out.Value, &reply)
end:
	if err != nil {
		err = s.failure(ErrCallFailed, err)
	}
	return reply, err
}

// run passes a command's output to the user, and the user's input to the
// command when it asks for some.
func (s *pluginSession) run(ctx context.Context, req vjext.Request, cio vjext.CommandIO) (reply vjext.Reply, err error) {
	var cancel context.CancelFunc
	var stream grpc.ClientStream
	var msg vjext.PluginMessage

	ctx, cancel = context.WithCancel(ctx)
	defer cancel()
	stream, err = s.conn.NewStream(ctx, &vjplugin.RunStream, vjplugin.RunMethod)
	if err != nil {
		goto end
	}
	err = send(stream, vjext.HostMessage{Request: &req})
	for err == nil {
		msg, err = receive(stream)
		if err != nil {
			goto end
		}
		_, err = cio.Stdout.Write(msg.Stdout)
		if err != nil {
			goto end
		}
		_, err = cio.Stderr.Write(msg.Stderr)
		if err != nil {
			goto end
		}
		if msg.Read > 0 {
			err = send(stream, readInput(cio.Stdin, msg.Read))
		}
		if msg.Reply != nil {
			reply = *msg.Reply
			break
		}
	}
end:
	if err != nil {
		err = s.failure(ErrCallFailed, err)
	}
	return reply, err
}

// readInput reads what the user types next. An error ends the input, as a
// closed terminal does.
func readInput(r io.Reader, size int) (m vjext.HostMessage) {
	var n int
	var err error

	m.Stdin = make([]byte, min(size, 1<<20))
	n, err = r.Read(m.Stdin)
	m.Stdin = m.Stdin[:n]
	m.EOF = err != nil
	return m
}

func send(stream grpc.ClientStream, m vjext.HostMessage) (err error) {
	var env *vjplugin.Envelope

	env, err = envelope(m)
	if err != nil {
		goto end
	}
	err = stream.SendMsg(env)
end:
	return err
}

func receive(stream grpc.ClientStream) (m vjext.PluginMessage, err error) {
	var env vjplugin.Envelope

	err = stream.RecvMsg(&env)
	if err != nil {
		goto end
	}
	err = json.Unmarshal(env.Value, &m)
end:
	return m, err
}

func envelope(v any) (env *vjplugin.Envelope, err error) {
	env = &vjplugin.Envelope{}
	env.Value, err = json.Marshal(v)
	return env, err
}

func (s *pluginSession) close() {
	s.client.Kill()
	s.guard.unwatch(s)
}
