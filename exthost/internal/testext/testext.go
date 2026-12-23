// Package testext is the extension the conformance tests run in every
// delivery.
package testext

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	vjext "github.com/newclarity/valjean-ext"
)

// Extension does one simple thing for each shortcode and command.
type Extension struct {
	// Name replaces the usual one.
	Name string
}

// Manifest describes the extension.
func (e Extension) Manifest() vjext.Manifest {
	name := e.Name
	if name == "" {
		name = "testext"
	}
	return vjext.Manifest{
		Name: name, Version: "v1.2.3", Description: "Tests Valjean", Author: "Test Author",
		Hooks:      []string{vjext.ShortcodeHook},
		Shortcodes: []string{"bold", "raw", "same", "blank", "fail", "panic", "echo", "big", "env", "badformat", "die"},
		Commands: []vjext.Command{
			{Name: "say", Description: "Say something", Args: &vjext.Args{Name: "words", Description: "What to say", Many: true}, Flags: []vjext.Flag{
				{Name: "upper", Short: "u", Description: "Use capitals", Type: vjext.BoolFlag},
				{Name: "times", Description: "How often", Type: vjext.IntFlag, Default: "1"},
				{Name: "to", Description: "Whom to tell", Type: vjext.StringsFlag},
				{Name: "mark", Description: "How to end", Type: vjext.StringFlag, Default: "."},
			}},
			{Name: "ask", Description: "Ask for a name and a number"},
			{Name: "test", Description: "More commands", Commands: []vjext.Command{
				{Name: "fail", Description: "Fail"},
				{Name: "sleep", Description: "Sleep until stopped"},
				{Name: "request", Description: "Print the request"},
			}},
		},
		Needs: vjext.Needs{Env: []vjext.EnvNeed{{Name: "TESTEXT_GRANTED", Reason: "To test it"}}},
	}
}

// ConvertShortcode converts one shortcode.
func (e Extension) ConvertShortcode(_ context.Context, req vjext.ShortcodeRequest) (resp vjext.ShortcodeResponse, err error) {
	switch req.Name {
	case "bold":
		resp = vjext.HTML("<strong>" + req.Content + "</strong>")
	case "raw":
		resp = vjext.Markdown("{{< raw " + req.Attributes["id"] + " >}}")
	case "same":
		resp = vjext.Unchanged()
	case "blank":
		resp = vjext.Markdown("")
	case "fail":
		err = errors.New("can't convert this one")
	case "panic":
		panic("lost")
	case "echo":
		var data []byte
		data, err = json.Marshal(req)
		resp = vjext.Markdown(string(data))
	case "big":
		resp = vjext.Markdown(strings.Repeat("0123456789abcdef", 6<<16)) // 6 MB
	case "env":
		resp = vjext.Markdown(environment())
	case "badformat":
		resp = vjext.ShortcodeResponse{Changed: true, Output: "x", Format: "pdf"}
	case "die":
		go func() { panic("giving up") }()
		time.Sleep(time.Minute)
	}
	return resp, err
}

// environment lists the variables that a clean environment wouldn't have.
func environment() string {
	var names []string
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "TESTEXT_") || name == "HOME" {
			names = append(names, name+"="+value)
		}
	}
	slices.Sort(names)
	return "env: " + strings.Join(names, " ")
}

// RunCommand runs one command.
func (e Extension) RunCommand(ctx context.Context, req vjext.CommandRequest, cio vjext.CommandIO) (err error) {
	switch strings.Join(req.Command, " ") {
	case "say":
		text := strings.Join(req.Args, " ") + req.Flags.String("mark")
		if req.Flags.Bool("upper") {
			text = strings.ToUpper(text)
		}
		for range req.Flags.Int("times") {
			_, err = fmt.Fprintf(cio.Stdout, "%s to %q\n", text, req.Flags.Strings("to"))
		}
		_, err = fmt.Fprintln(cio.Stderr, "said")
	case "ask":
		var name, number string
		in := bufio.NewReader(cio.Stdin)
		_, err = fmt.Fprint(cio.Stdout, "Name? ")
		name, _ = in.ReadString('\n')
		_, err = fmt.Fprint(cio.Stdout, "Number? ")
		number, err = in.ReadString('\n')
		if err == io.EOF {
			err = nil
		}
		_, err = fmt.Fprintf(cio.Stdout, "\n%s has %s\n", strings.TrimSpace(name), strings.TrimSpace(number))
	case "test fail":
		_, err = fmt.Fprintln(cio.Stdout, "trying")
		err = errors.New("it didn't work")
	case "test sleep":
		_, err = fmt.Fprintln(cio.Stdout, "sleeping", os.Getpid())
		select {
		case <-ctx.Done():
			_, err = fmt.Fprintln(cio.Stdout, "woken")
		case <-time.After(time.Minute):
		}
	case "test request":
		var data []byte
		data, err = json.Marshal(req, json.Deterministic(true))
		_, err = fmt.Fprintln(cio.Stdout, string(data))
	default:
		err = errors.New("no such command")
	}
	return err
}
