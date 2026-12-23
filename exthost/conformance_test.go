package exthost

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean/exthost/internal/testext"
)

// programs has testext built each way, filled in by TestMain.
var programs = map[string]dt.Filepath{}

func TestMain(m *testing.M) {
	os.Exit(func() int {
		err := dt.EnsureUserHomeDir()
		if err != nil {
			panic(err)
		}
		dir, err := os.MkdirTemp("", "exthost")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(dir)
		for _, name := range []string{"asplugin", "asexec"} {
			out := filepath.Join(dir, name+".exe") // Any system runs that name.
			cmd := exec.Command("go", "build", "-o", out, "./internal/testext/"+name)
			cmd.Stderr = os.Stderr
			err = cmd.Run()
			if err != nil {
				panic(err)
			}
			programs[name] = dt.Filepath(out)
		}
		return m.Run()
	}())
}

// deliveries runs a test against testext compiled in, as a plugin and as a
// program run once per call.
func deliveries(t *testing.T, f func(*testing.T, *Host)) {
	t.Helper()
	t.Setenv("TESTEXT_GRANTED", "yes")
	t.Setenv("TESTEXT_SECRET", "no")
	t.Run("import", func(t *testing.T) {
		f(t, New(Args{Compiled: []vjext.Extension{testext.Extension{}}}))
	})
	for _, name := range []string{"asplugin", "asexec"} {
		t.Run(name, func(t *testing.T) {
			s, author := newStore(t)
			install(t, s, author.signed(t, programs[name]))
			f(t, newHost(t, s))
		})
	}
}

func newHost(t *testing.T, s *Store) *Host {
	t.Helper()
	h := New(Args{Store: s, Version: "v9.9.9"})
	t.Cleanup(h.Close)
	return h
}

// author is someone the store trusts.
type author struct {
	keyFile dt.Filepath
	key     AuthorKey
}

func newAuthor(t *testing.T) (a author) {
	t.Helper()
	a.keyFile = dt.Filepath(filepath.Join(t.TempDir(), "author.key"))
	key, err := GenerateKey(a.keyFile)
	if err != nil {
		t.Fatal(err)
	}
	a.key = key
	return a
}

// signed returns a signed copy of a program.
func (a author) signed(t *testing.T, program dt.Filepath) dt.Filepath {
	t.Helper()
	data, err := program.ReadFile()
	if err != nil {
		t.Fatal(err)
	}
	return a.signedData(t, data)
}

func (a author) signedData(t *testing.T, data []byte) dt.Filepath {
	t.Helper()
	fp := dt.Filepath(filepath.Join(t.TempDir(), "ext.exe"))
	err := fp.WriteFile(data, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Sign(fp, a.keyFile)
	if err != nil {
		t.Fatal(err)
	}
	return fp
}

func newStore(t *testing.T) (s *Store, a author) {
	t.Helper()
	s, err := OpenStoreAt(dt.DirPath(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	a = newAuthor(t)
	err = s.Trust(a.key, "Test Author")
	if err != nil {
		t.Fatal(err)
	}
	return s, a
}

func install(t *testing.T, s *Store, file dt.Filepath) {
	t.Helper()
	c, err := newHost(t, s).Check(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	err = c.Install()
	if err != nil {
		t.Fatal(err)
	}
}

func shortcode(name string) vjext.ShortcodeRequest {
	return vjext.ShortcodeRequest{
		Name: name, Attributes: map[string]string{"id": "7"}, Values: []string{"é \"x\""}, Content: "a <b> & \u2028 c",
		Source: "[" + name + "]", Format: vjext.MarkdownFormat, ChangedBy: []string{}, Post: vjext.Post{ID: 12, Type: "post"},
	}
}

func TestShortcodeConformance(t *testing.T) {
	const own = "what Valjean made"
	unchanged := func(req *vjext.ShortcodeRequest) { req.Output, req.ChangedBy = own, []string{"valjean"} }
	deliveries(t, func(t *testing.T, h *Host) {
		p := h.Pipeline(Settings{})
		defer p.Close()
		for _, tt := range []struct {
			name, output, format string
			changedBy            []string
			failed               string
		}{
			{"bold", "<strong>a <b> & \u2028 c</strong>", vjext.HTMLFormat, []string{"valjean", "testext"}, ""},
			{"raw", "{{< raw 7 >}}", vjext.MarkdownFormat, []string{"valjean", "testext"}, ""},
			{"same", own, vjext.MarkdownFormat, []string{"valjean"}, ""},
			{"blank", own, vjext.MarkdownFormat, []string{"valjean"}, ""},
			{"fail", own, vjext.MarkdownFormat, []string{"valjean"}, "testext: can't convert this one"},
			{"panic", own, vjext.MarkdownFormat, []string{"valjean"}, "testext: panic: lost"},
			{"badformat", own, vjext.MarkdownFormat, []string{"valjean"}, "pdf"},
			{"big", strings.Repeat("0123456789abcdef", 6<<16), vjext.MarkdownFormat, []string{"valjean", "testext"}, ""},
			{"echo", `{"name":"echo","attributes":{"id":"7"},"values":["é \"x\""],"content":"a <b> & ` + "\u2028" + ` c","source":"[echo]",` +
				`"output":"what Valjean made","format":"markdown","changed_by":["valjean"],"post":{"id":12,"type":"post"}}`,
				vjext.MarkdownFormat, []string{"valjean", "testext"}, ""},
		} {
			req := shortcode(tt.name)
			unchanged(&req)
			if !p.Handles(tt.name) {
				t.Errorf("%s: not handled", tt.name)
			}
			out, errs := p.Convert(t.Context(), req)
			if out.Output != tt.output || out.Format != tt.format || !reflect.DeepEqual(out.ChangedBy, tt.changedBy) {
				t.Errorf("%s: got %.300q %s %q", tt.name, out.Output, out.Format, out.ChangedBy)
			}
			if (len(errs) > 0) != (tt.failed != "") || (len(errs) > 0 && !strings.Contains(errs[0].Error(), tt.failed)) {
				t.Errorf("%s: errors %q, want %q", tt.name, errs, tt.failed)
			}
			if p.Err() != nil {
				t.Fatalf("%s: %v", tt.name, p.Err())
			}
		}
		if p.Handles("other") {
			t.Error("handles a shortcode it didn't declare")
		}
	})
}

func TestEnvironment(t *testing.T) {
	deliveries(t, func(t *testing.T, h *Host) {
		if h.Entries()[0].Installed == nil {
			t.Skip("compiled in, so it shares Valjean's environment")
		}
		p := h.Pipeline(Settings{})
		defer p.Close()
		out, _ := p.Convert(t.Context(), shortcode("env"))
		if out.Output != "env: TESTEXT_GRANTED=yes" {
			t.Errorf("got %q, %v", out.Output, p.Err())
		}
	})
}

func TestCommandConformance(t *testing.T) {
	flags := vjext.Flags{"upper": {"true"}, "times": {"2"}, "to": {"a", "b"}, "mark": {"!"}}
	deliveries(t, func(t *testing.T, h *Host) {
		for _, tt := range []struct {
			name                  string
			req                   vjext.CommandRequest
			stdin, stdout, stderr string
		}{
			{"flags and words", vjext.CommandRequest{Command: []string{"say"}, Args: []string{"hé", "you"}, Flags: flags},
				"", strings.Repeat("HÉ YOU! to [\"a\" \"b\"]\n", 2), "said\n"},
			{"reads input", vjext.CommandRequest{Command: []string{"ask"}}, "Ann\n42\n", "Name? Number? \nAnn has 42\n", ""},
			{"input ends", vjext.CommandRequest{Command: []string{"ask"}}, "Ann", "Name? Number? \nAnn has \n", ""},
			{"fails", vjext.CommandRequest{Command: []string{"test", "fail"}}, "", "trying\n", "Error: it didn't work\n"},
			{"site stays private", vjext.CommandRequest{Command: []string{"test", "request"}, Args: []string{}, Flags: vjext.Flags{}, SiteDir: "/secret", DryRun: true, Verbosity: 2},
				"", `{"command":["test","request"],"args":[],"flags":{},"dry_run":true,"force":false,"quiet":false,"verbosity":2}` + "\n", ""},
		} {
			t.Run(tt.name, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				err := h.RunCommand(t.Context(), h.Entries()[0], vjext.Command{Name: tt.req.Command[0]}, tt.req,
					vjext.CommandIO{Stdin: strings.NewReader(tt.stdin), Stdout: &stdout, Stderr: &stderr})
				// The app prints an error unless the program did.
				if err != nil && !errors.Is(err, ErrCommandFailed) {
					fmt.Fprintf(&stderr, "Error: %v\n", err)
				}
				if stdout.String() != tt.stdout || stderr.String() != tt.stderr {
					t.Errorf("stdout %q\nwant   %q\nstderr %q\nwant   %q", stdout.String(), tt.stdout, stderr.String(), tt.stderr)
				}
			})
		}
	})
}

// A program that dies must stop the conversion, not leave gaps in the pages.
func TestProgramThatDies(t *testing.T) {
	deliveries(t, func(t *testing.T, h *Host) {
		if h.Entries()[0].Installed == nil {
			t.Skip("it would take the test with it")
		}
		p := h.Pipeline(Settings{})
		defer p.Close()
		_, _ = p.Convert(t.Context(), shortcode("die"))
		if p.Err() == nil || !strings.Contains(p.Err().Error(), "giving up") {
			t.Errorf("Err() = %v, want what the program printed", p.Err())
		}
		if p.Handles("bold") {
			t.Error("still handles shortcodes")
		}
	})
}

// A command that needs the terminal runs in a program of its own, even from a
// program that could be a plugin.
func TestTerminalCommand(t *testing.T) {
	s, a := newStore(t)
	install(t, s, a.signed(t, programs["asplugin"]))
	h := newHost(t, s)
	var stdout bytes.Buffer
	err := h.RunCommand(t.Context(), h.Entries()[0], vjext.Command{Name: "test", Terminal: true}, vjext.CommandRequest{Command: []string{"test", "request"}},
		vjext.CommandIO{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stdout})
	if err != nil || !strings.HasPrefix(stdout.String(), `{"command":["test","request"]`) {
		t.Errorf("got %q, %v", stdout.String(), err)
	}
	s2, _, err := h.open(t.Context(), h.Entries()[0], true)
	if _, ok := s2.(*execSession); !ok {
		t.Errorf("opened %T, %v", s2, err)
	}
}
