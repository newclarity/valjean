package exthost

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mikeschinkel/go-dt"
	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean/exthost/internal/testext"
)

// script is a signed extension in sh, which also shows that one needs no Go.
// Its hook runs body.
func (a author) script(t *testing.T, body string, change func(*vjext.Manifest)) dt.Filepath {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	m := vjext.Manifest{
		Name: "script", Version: "v1.0.0", Description: "A script", Hooks: []string{"shortcode"}, Shortcodes: []string{"b"},
		Protocols: map[string][]int{vjext.ExecProtocol: {1}},
	}
	if change != nil {
		change(&m)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return a.signedData(t, []byte("#!/bin/sh\ncase $1 in\ndescribe) cat <<'EOF'\n"+string(data)+"\nEOF\n;;\nhook)\n"+body+"\n;;\nesac\n"))
}

func leftovers(t *testing.T, s *Store) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(string(s.programsDir()))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestCheckRefuses(t *testing.T) {
	s, a := newStore(t)
	stranger := newAuthor(t)
	ran := filepath.Join(t.TempDir(), "ran")
	edit := func(f func(fp dt.Filepath)) dt.Filepath {
		fp := a.signedData(t, []byte("#!/bin/sh\ntouch "+ran+"\n"))
		f(fp)
		return fp
	}
	for _, tt := range []struct {
		name string
		file dt.Filepath
		want error
	}{
		{"unsigned", edit(func(fp dt.Filepath) { must(t, (fp + SignatureExt).Remove()) }), ErrNoSignature},
		{"changed after signing", edit(func(fp dt.Filepath) { must(t, fp.WriteFile([]byte("#!/bin/sh\ntouch "+ran+" # x\n"), 0o600)) }), ErrInvalidSignature},
		{"checksum changed too", edit(func(fp dt.Filepath) {
			must(t, fp.WriteFile([]byte("#!/bin/sh\ntouch "+ran+" # x\n"), 0o600))
			sig, err := readSignature(fp)
			must(t, err)
			sig.SHA256, err = hashFile(fp)
			must(t, err)
			data, err := json.Marshal(sig)
			must(t, err)
			must(t, (fp+SignatureExt).WriteFile(data, 0o600))
		}), ErrInvalidSignature},
		{"someone else's signature under a trusted key", edit(func(fp dt.Filepath) {
			_, err := Sign(fp, stranger.keyFile)
			must(t, err)
			sig, err := readSignature(fp)
			must(t, err)
			sig.Key = a.key
			data, err := json.Marshal(sig)
			must(t, err)
			must(t, (fp+SignatureExt).WriteFile(data, 0o600))
		}), ErrInvalidSignature},
		{"unknown author", edit(func(fp dt.Filepath) {
			_, err := Sign(fp, stranger.keyFile)
			must(t, err)
		}), ErrUnknownAuthor},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newHost(t, s).Check(t.Context(), tt.file)
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if _, err = os.Stat(ran); err == nil {
				t.Error("the program ran")
			}
			if names := leftovers(t, s); len(names) > 0 {
				t.Errorf("left behind %q", names)
			}
		})
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCheckRefusesManifests(t *testing.T) {
	s, a := newStore(t)
	reserved := Reserved{Commands: []string{"convert"}, Flags: []string{"site"}, Shorts: []string{"s"}}
	command := func(c vjext.Command) func(*vjext.Manifest) {
		return func(m *vjext.Manifest) { m.Commands = []vjext.Command{c} }
	}
	for _, tt := range []struct {
		name   string
		change func(*vjext.Manifest)
		want   error
		says   string
	}{
		{"newer protocol", func(m *vjext.Manifest) { m.Protocols = map[string][]int{vjext.ExecProtocol: {2, 3}} }, ErrUnsupportedVersion, "valjean.exec v2, valjean.exec v3"},
		{"no protocol", func(m *vjext.Manifest) { m.Protocols = nil }, ErrUnsupportedVersion, "none"},
		{"newer hook", func(m *vjext.Manifest) { m.Hooks = append(m.Hooks, "front-matter") }, ErrUnknownHook, "front-matter"},
		{"terminal for a plugin", func(m *vjext.Manifest) {
			m.Protocols = map[string][]int{vjext.PluginProtocol: {1}}
			m.Commands = []vjext.Command{{Name: "ui", Terminal: true}}
		}, ErrNeedsTerminal, ""},
		{"built-in command", command(vjext.Command{Name: "convert"}), ErrConflict, "convert"},
		{"global flag", command(vjext.Command{Name: "x", Flags: []vjext.Flag{{Name: "site", Type: "string"}}}), ErrConflict, "site"},
		{"global flag's letter, in a subcommand", command(vjext.Command{Name: "x", Commands: []vjext.Command{{Name: "y", Flags: []vjext.Flag{{Name: "z", Short: "s", Type: "string"}}}}}), ErrConflict, "flag=z"},
		{"another extension's name", func(m *vjext.Manifest) { m.Name = "testext" }, ErrConflict, "testext"},
		{"another extension's command", command(vjext.Command{Name: "say"}), ErrConflict, "say"},
		{"Valjean's name", func(m *vjext.Manifest) { m.Name = "valjean" }, ErrConflict, ""},
		{"path for a name", func(m *vjext.Manifest) { m.Name = "../../x" }, vjext.ErrInvalidManifest, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := New(Args{Store: s, Reserved: reserved, Compiled: []vjext.Extension{testext.Extension{}}})
			_, err := h.Check(t.Context(), a.script(t, "", tt.change))
			if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.says) {
				t.Errorf("err = %v, want %v saying %q", err, tt.want, tt.says)
			}
		})
	}
}

func TestInstallUpdateRemove(t *testing.T) {
	s, a := newStore(t)
	install(t, s, a.script(t, "", nil))
	again, err := OpenStoreAt(s.dir)
	must(t, err)
	c, err := newHost(t, again).Check(t.Context(), a.script(t, "", func(m *vjext.Manifest) { m.Version = "v1.1.0" }))
	must(t, err)
	if c.Replaces != "v1.0.0" || c.AuthorName != "Test Author" {
		t.Errorf("replaces %q, author %q", c.Replaces, c.AuthorName)
	}
	must(t, c.Install())
	in, ok := again.Find("script")
	if !ok || in.Manifest.Version != "v1.1.0" || len(again.Extensions) != 1 {
		t.Errorf("after the update: %+v", again.Extensions)
	}
	if !errors.Is(again.Untrust(a.key), ErrAuthorInUse) {
		t.Error("untrusted the author of an installed extension")
	}

	other := newAuthor(t)
	must(t, again.Trust(other.key, "Other"))
	_, err = newHost(t, again).Check(t.Context(), other.script(t, "", nil))
	if !errors.Is(err, ErrAuthorChanged) {
		t.Errorf("another author's update: %v", err)
	}

	must(t, again.Remove("script"))
	if names := leftovers(t, again); len(names) > 0 || !errors.Is(again.Remove("script"), ErrNotInstalled) {
		t.Errorf("left behind %q", names)
	}
	must(t, again.Untrust(a.key))
}

func TestChangedProgramDoesNotRun(t *testing.T) {
	for name, file := range programs {
		s, a := newStore(t)
		install(t, s, a.signed(t, file))
		f, err := os.OpenFile(string(s.Program("testext")), os.O_APPEND|os.O_WRONLY, 0)
		must(t, err)
		_, err = f.WriteString("x")
		must(t, err)
		must(t, f.Close())
		h := newHost(t, s)
		p := h.Pipeline(Settings{})
		_, _ = p.Convert(t.Context(), shortcode("raw"))
		if !errors.Is(p.Err(), ErrProgramChanged) {
			t.Errorf("%s: shortcode: %v", name, p.Err())
		}
		err = h.RunCommand(t.Context(), h.Entries()[0], vjext.Command{Name: "say"}, vjext.CommandRequest{Command: []string{"say"}}, vjext.CommandIO{})
		if !errors.Is(err, ErrProgramChanged) {
			t.Errorf("%s: command: %v", name, err)
		}
	}
}

func TestScript(t *testing.T) {
	for _, tt := range []struct {
		name, body, output string
		want               error
	}{
		{"works", `echo '{"shortcode":{"changed":true,"output":"from sh"}}'`, "from sh", nil},
		{"unsupported protocol", "echo 'I speak version 7' >&2; exit 76", "", ErrUnsupportedVersion},
		{"fails", "echo 'no awk here' >&2; exit 1", "", ErrProgramFailed},
		{"prints something else", "echo hello", "", ErrInvalidReply},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, a := newStore(t)
			install(t, s, a.script(t, tt.body, nil))
			p := newHost(t, s).Pipeline(Settings{})
			out, _ := p.Convert(t.Context(), shortcode("b"))
			if out.Output != tt.output || !errors.Is(p.Err(), tt.want) {
				t.Errorf("got %q, %v; want %q, %v", out.Output, p.Err(), tt.output, tt.want)
			}
		})
	}
}

func TestPipelineOrder(t *testing.T) {
	h := New(Args{Compiled: []vjext.Extension{testext.Extension{Name: "a"}, noCommands{testext.Extension{Name: "b"}}, noCommands{testext.Extension{Name: "c"}}}})
	for _, tt := range []struct {
		settings Settings
		want     string
	}{
		{Settings{}, "a b c"},
		{Settings{Order: []string{"c", "gone"}}, "c a b"},
		{Settings{Order: []string{"b", "a"}, Enabled: map[string]bool{"b": false, "c": true}}, "a c"},
	} {
		p := h.Pipeline(tt.settings)
		out, errs := p.Convert(t.Context(), shortcode("raw"))
		if got := strings.Join(out.ChangedBy, " "); got != tt.want || len(errs) > 0 {
			t.Errorf("%+v ran %q, %v; want %q", tt.settings, got, errs, tt.want)
		}
	}
	if got := h.Unknown(Settings{Order: []string{"c", "gone"}, Enabled: map[string]bool{"off": false, "lost": true}}); strings.Join(got, " ") != "gone lost" {
		t.Errorf("Unknown() = %q", got)
	}
}

// noCommands is an extension without its commands, so that two don't clash.
type noCommands struct{ testext.Extension }

func (n noCommands) Manifest() vjext.Manifest {
	m := n.Extension.Manifest()
	m.Commands = nil
	return m
}

func TestStoreRefuses(t *testing.T) {
	for name, text := range map[string]string{
		"a newer version":      `{"version":2}`,
		"a name with a path":   `{"version":1,"extensions":[{"manifest":{"name":"../x","version":"v1","hooks":["shortcode"],"shortcodes":["b"]}}]}`,
		"something else":       `[]`,
		"text that isn't JSON": `nope`,
	} {
		dir := t.TempDir()
		must(t, os.WriteFile(filepath.Join(dir, string(StoreFile)), []byte(text), 0o600))
		_, err := OpenStoreAt(dt.DirPath(dir))
		if !errors.Is(err, ErrReadingStore) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestKeyFile(t *testing.T) {
	a := newAuthor(t)
	info, err := os.Stat(string(a.keyFile))
	must(t, err)
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("key file mode %v", info.Mode())
	}
	_, err = GenerateKey(a.keyFile)
	if !errors.Is(err, ErrKeyFileExists) {
		t.Errorf("overwrote a key: %v", err)
	}
	for _, key := range []string{"", "abc", "AAAA", string(a.key) + "\n"} {
		_, err = ParseAuthorKey(key)
		if !errors.Is(err, ErrInvalidKey) {
			t.Errorf("ParseAuthorKey(%q): %v", key, err)
		}
	}
}
