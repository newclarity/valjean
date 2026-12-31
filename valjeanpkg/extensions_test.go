//go:build unix

package valjeanpkg_test

import (
	"bufio"
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

// app is the real program with a home folder of its own.
type app struct {
	exe, dir string
	env      []string
}

func newApp(t *testing.T) (a app) {
	t.Helper()
	a.dir = t.TempDir()
	a.exe = filepath.Join(a.dir, "valjean")
	goBuild(t, a.exe, "../cmd/valjean")
	home := filepath.Join(a.dir, "home")
	mkdir(t, home)
	a.env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"))
	return a
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	err := os.MkdirAll(dir, 0o755)
	if err != nil {
		t.Fatal(err)
	}
}

func goBuild(t *testing.T, out, pkg string) {
	t.Helper()
	text, err := exec.Command("go", "build", "-o", out, pkg).CombinedOutput()
	if err != nil {
		t.Fatalf("go build %s: %v\n%s", pkg, err, text)
	}
}

func (a app) command(words ...string) *exec.Cmd {
	cmd := exec.Command(a.exe, words...)
	cmd.Env = a.env
	return cmd
}

// run runs a command line and returns its stdout, stderr and exit code.
func (a app) run(t *testing.T, stdin string, words ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := a.command(words...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
}

// must runs a command line that has to succeed.
func (a app) must(t *testing.T, words ...string) (stdout string) {
	t.Helper()
	stdout, stderr, code := a.run(t, "", words...)
	if code != 0 {
		t.Fatalf("%q: exit %d\n%s%s", words, code, stdout, stderr)
	}
	return stdout
}

// sign signs a program and returns the author's public key.
func (a app) sign(t *testing.T, program string) (key string) {
	t.Helper()
	keyFile := filepath.Join(a.dir, "author.key")
	if _, err := os.Stat(keyFile); err != nil {
		a.must(t, "plugin", "keygen", keyFile)
	}
	a.must(t, "plugin", "sign", "--key", keyFile, program)
	var sig struct {
		Key string `json:"key"`
	}
	err := json.Unmarshal([]byte(readFile(t, program+".sig")), &sig)
	if err != nil {
		t.Fatal(err)
	}
	return sig.Key
}

// script writes an extension in sh that converts [example].
func (a app) script(t *testing.T, version, output string) (file string) {
	t.Helper()
	manifest, err := json.Marshal(vjext.Manifest{
		Name: "gallery", Version: version, Description: "Test", Hooks: []string{"shortcode"}, Shortcodes: []string{"example"},
		Protocols: map[string][]int{vjext.ExecProtocol: {1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := json.Marshal(vjext.Reply{Shortcode: &vjext.ShortcodeResponse{Changed: true, Output: output}})
	if err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(a.dir, "gallery")
	writeFile(t, file, "#!/bin/sh\ncase $1 in\ndescribe) echo '"+string(manifest)+"' ;;\nhook) echo '"+string(reply)+"' ;;\nesac\n")
	return file
}

func TestInstalledExtensionConverts(t *testing.T) {
	a := newApp(t)
	file := a.script(t, "v1.0.0", "{{< from-the-extension >}}")
	key := a.sign(t, file)

	_, stderr, code := a.run(t, "y\n", "plugin", "add", file)
	if code == 0 || !strings.Contains(stderr, "plugin trust --name <author> "+key) {
		t.Fatalf("add from an unknown author: exit %d, %s", code, stderr)
	}
	a.must(t, "plugin", "trust", "--name", "Ann", key)
	for _, answer := range []string{"", "\n", "n\n"} {
		stdout, _, _ := a.run(t, answer, "plugin", "add", file)
		if !strings.Contains(stdout, "signed by Ann") || !strings.Contains(stdout, "not installed") {
			t.Errorf("answer %q:\n%s", answer, stdout)
		}
	}
	stdout, _, _ := a.run(t, "y\n", "plugin", "add", file)
	if !strings.Contains(stdout, "installed gallery v1.0.0") {
		t.Fatalf("add:\n%s", stdout)
	}

	site := filepath.Join(a.dir, "site")
	config := filepath.Join(site, ".valjean", "config.json")
	mkdir(t, filepath.Dir(config))
	convert := func(text string) (stdout, stderr string, found bool) {
		writeFile(t, config, text)
		stdout, stderr, _ = a.run(t, "", "convert", "--force", "--site", site, shortcodeSite(t, a.dir))
		for _, data := range readTree(t, filepath.Join(site, "content")) {
			found = found || bytes.Contains(data, []byte("{{< from-the-extension >}}"))
		}
		return stdout, stderr, found
	}
	stdout, stderr, found := convert(`{"media":{"download":false},"extensions":{"order":["gallery","lost"]}}`)
	if !found || !strings.Contains(stdout, "shortcodes changed by extensions: gallery 1") || !strings.Contains(stdout, "names the extension lost") {
		t.Errorf("convert: found %v\n%s%s", found, stdout, stderr)
	}
	stdout, _, found = convert(`{"media":{"download":false},"extensions":{"enabled":{"gallery":false}}}`)
	if found || strings.Contains(stdout, "changed by extensions") || !strings.Contains(a.must(t, "plugin", "list", "--site", site), "off for this site") {
		t.Errorf("turned off:\n%s", stdout)
	}

	// A program changed behind Valjean's back stops the conversion.
	program := filepath.Join(a.dir, "home", ".config", "valjean", "plugins", "gallery")
	writeFile(t, program, readFile(t, program)+"# changed\n")
	stdout, stderr, _ = convert(`{"media":{"download":false}}`)
	if !strings.Contains(stderr, "has changed since you installed it") || strings.Contains(stdout, "wrote") {
		t.Errorf("changed program:\n%s%s", stdout, stderr)
	}
	a.must(t, "plugin", "remove", "gallery")
	if got := a.must(t, "plugin", "list"); !strings.Contains(got, "no extensions") {
		t.Errorf("after remove:\n%s", got)
	}
}

// shortcodeSite is a WordPress export with one post that uses [example].
func shortcodeSite(t *testing.T, dir string) (file string) {
	t.Helper()
	export := strings.Replace(readFile(t, "../testdata/example/export.xml"), "<content:encoded><![CDATA[", "<content:encoded><![CDATA[[example]\n\n", 1)
	writeFile(t, filepath.Join(dir, "export.xml"), export)
	file = filepath.Join(dir, "example.test.yaml")
	writeFile(t, file, "key: example\ndomains: [example.test]\nsources:\n  wxr: export.xml\n")
	return file
}

// A broken list of extensions must not break what doesn't need it.
func TestBrokenStore(t *testing.T) {
	a := newApp(t)
	dir := filepath.Join(a.dir, "home", ".config", "valjean")
	mkdir(t, dir)
	writeFile(t, filepath.Join(dir, "extensions.json"), "{")
	a.must(t, "help")
	for _, words := range [][]string{{"plugin", "list"}, {"check", "--site", t.TempDir(), siteFile}} {
		_, stderr, code := a.run(t, "", words...)
		if code == 0 || !strings.Contains(stderr, "reading the list of installed extensions") {
			t.Errorf("%q: exit %d, %s", words, code, stderr)
		}
	}
}

func alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// No extension may outlive Valjean, however Valjean ends.
func TestStoppingStopsExtensions(t *testing.T) {
	a := newApp(t)
	for _, name := range []string{"asplugin", "asexec"} {
		file := filepath.Join(a.dir, name)
		goBuild(t, file, "../exthost/internal/testext/"+name)
		a.must(t, "plugin", "trust", "--name", "Ann", a.sign(t, file))
		a.must(t, "plugin", "add", "--yes", file)
		for _, tt := range []struct {
			name  string
			sig   syscall.Signal
			group bool // as Ctrl-C in a terminal, which every program gets
			code  int
		}{
			{"Ctrl-C", syscall.SIGINT, true, map[string]int{"asplugin": 130, "asexec": 0}[name]},
			{"terminated", syscall.SIGTERM, false, 143},
			{"killed", syscall.SIGKILL, false, -1},
		} {
			if name == "asexec" && tt.sig == syscall.SIGKILL {
				continue // Like any program a shell runs, it goes on.
			}
			t.Run(name+" "+tt.name, func(t *testing.T) {
				cmd := a.command("test", "sleep")
				cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
				out, err := cmd.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				err = cmd.Start()
				if err != nil {
					t.Fatal(err)
				}
				line, err := bufio.NewReader(out).ReadString('\n')
				child, convErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "sleeping ")))
				if err != nil || convErr != nil || !alive(child) {
					t.Fatalf("first line %q, %v", line, err)
				}
				pid := cmd.Process.Pid
				if tt.group {
					pid = -pid
				}
				start := time.Now()
				err = syscall.Kill(pid, tt.sig)
				if err != nil {
					t.Fatal(err)
				}
				err = cmd.Wait()
				if code := cmd.ProcessState.ExitCode(); code != tt.code {
					t.Errorf("exit %d (%v), want %d", code, err, tt.code)
				}
				for alive(child) && time.Since(start) < 10*time.Second {
					time.Sleep(50 * time.Millisecond)
				}
				if alive(child) {
					t.Errorf("the extension still runs")
				}
			})
		}
		a.must(t, "plugin", "remove", "testext")
	}
}

// Someone with several copies must be able to tell them apart.
func TestVersion(t *testing.T) {
	a := newApp(t)
	for _, word := range []string{"version", "--version"} {
		stdout, stderr, code := a.run(t, "", word)
		if code != 0 || !strings.HasPrefix(stdout, "valjean dev") {
			t.Errorf("%s: exit %d, %q, %s", word, code, stdout, stderr)
		}
	}
	real := valjean.Version
	valjean.Version = "v1.2.3"
	t.Cleanup(func() { valjean.Version = real })
	res := run(t, "version")
	if res.Err != nil || res.Stdout != "valjean v1.2.3\n" {
		t.Errorf("a release: %v, %q", res.Err, res.Stdout)
	}
}

// Extensions can't take the name of a command Valjean has.
func TestCommandNamesAreReserved(t *testing.T) {
	res := run(t, "help")
	_, list, _ := strings.Cut(res.Stdout, "COMMANDS:\n")
	list, _, _ = strings.Cut(list, "\n\n")
	var names []string
	for line := range strings.Lines(list) {
		names = append(names, strings.Fields(line)[0])
	}
	if strings.Join(names, " ") != strings.Join(valjean.CommandNames, " ") {
		t.Errorf("valjean.CommandNames is %q, but help lists %q", valjean.CommandNames, names)
	}
}
