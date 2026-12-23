// Package exthost runs Valjean's extensions: the ones compiled in, the
// programs that stay running as plugins, and the programs run once per call.
// It also keeps the list of installed programs and the authors the user trusts.
package exthost

import (
	"fmt"
	"slices"
	"strings"

	vjext "github.com/newclarity/valjean-ext"
)

// MaxCommands is how many commands all extensions together can add,
// subcommands included.
const MaxCommands = 64

// ownName is Valjean's own stage in the shortcode pipeline.
const ownName = "valjean"

// hooks are the hooks this Valjean offers.
var hooks = []string{vjext.ShortcodeHook}

// protocols are the versions of each protocol this Valjean speaks.
var protocols = map[string][]int{
	vjext.PluginProtocol: {vjext.PluginVersion1},
	vjext.ExecProtocol:   {vjext.ExecVersion1},
}

// Reserved is what extensions' commands can't use because the app does.
type Reserved struct {
	Commands []string
	// Flags and Shorts are the global flags.
	Flags  []string
	Shorts []string
}

// Args is what a Host needs.
type Args struct {
	// Store has the installed programs; nil means none.
	Store *Store
	// StoreErr is why the store couldn't be read. It fails what needs the
	// store, and leaves the rest of the app working.
	StoreErr error
	// Compiled are the extensions compiled in, usually vjext.Registered().
	Compiled []vjext.Extension
	// Version is Valjean's own, which extensions see.
	Version  string
	Reserved Reserved
	// Exit ends the process after an interrupt; nil means os.Exit.
	Exit func(code int)
}

// Host is the extensions of one run.
type Host struct {
	args    Args
	entries []*Entry
	guard   *guard
}

// Entry is one extension, whether or not it can be used.
type Entry struct {
	Manifest vjext.Manifest
	// Installed is nil for an extension compiled in.
	Installed *Installed
	// Problem says why the extension can't be used; nil means it can.
	Problem error
	ext     vjext.Extension
}

// Delivery says how the extension runs.
func (e *Entry) Delivery() (text string) {
	var proto string
	var version int
	var err error

	text = "compiled in"
	if e.Installed == nil {
		goto end
	}
	proto, version, err = choose(e.Manifest, false)
	text = fmt.Sprintf("%s v%d", proto, version)
	if err != nil {
		text = "no shared protocol"
	}
end:
	return text
}

// New lists the extensions. It starts none of them, and one that can't be used
// stays in the list with its problem.
func New(args Args) (h *Host) {
	h = &Host{args: args, guard: newGuard(args.Exit)}
	for _, ext := range args.Compiled {
		h.add(&Entry{Manifest: ext.Manifest(), Problem: vjext.Check(ext), ext: ext})
	}
	if args.Store != nil {
		for i := range args.Store.Extensions {
			in := &args.Store.Extensions[i]
			h.add(&Entry{Manifest: in.Manifest, Problem: usable(in.Manifest), Installed: in})
		}
	}
	return h
}

func (h *Host) add(e *Entry) {
	if e.Problem == nil {
		e.Problem = h.conflict(e.Manifest)
	}
	h.entries = append(h.entries, e)
}

// Entries returns every extension, the ones compiled in first.
func (h *Host) Entries() []*Entry {
	return h.entries
}

// Find returns the extension with a name.
func (h *Host) Find(name string) (e *Entry) {
	for _, entry := range h.entries {
		if entry.Manifest.Name == name {
			e = entry
			break
		}
	}
	return e
}

// Store returns the installed programs and trusted authors, to change them.
func (h *Host) Store() (s *Store, err error) {
	s, err = h.args.Store, h.args.StoreErr
	if s == nil && err == nil {
		err = NewErr(ErrReadingStore)
	}
	return s, err
}

// Close stops every extension still running.
func (h *Host) Close() {
	h.guard.close()
}

// conflict reports what an extension has in common with the app or with an
// extension before it.
func (h *Host) conflict(m vjext.Manifest) (err error) {
	var taken map[string]string

	if m.Name == ownName {
		err = NewErr(ErrConflict, "extension", m.Name, "reason", "the name is Valjean's own")
		goto end
	}
	if countCommands(m.Commands)+h.commands() > MaxCommands {
		err = NewErr(ErrTooManyCommands, "extension", m.Name, "most", MaxCommands)
		goto end
	}
	taken = map[string]string{}
	for _, name := range h.args.Reserved.Commands {
		taken[name] = "this program"
	}
	for _, e := range h.entries {
		if e.Manifest.Name == m.Name {
			err = NewErr(ErrConflict, "extension", m.Name, "reason", "another extension has the same name")
			goto end
		}
		if e.Problem != nil {
			continue
		}
		for _, c := range e.Manifest.Commands {
			taken[c.Name] = e.Manifest.Name
		}
	}
	for _, c := range m.Commands {
		if taken[c.Name] != "" {
			err = NewErr(ErrConflict, "extension", m.Name, "command", c.Name, "used_by", taken[c.Name])
			goto end
		}
	}
	err = h.flagConflict(m.Name, m.Commands)
end:
	return err
}

// commands counts the commands of the extensions that can be used.
func (h *Host) commands() (n int) {
	for _, e := range h.entries {
		if e.Problem == nil {
			n += countCommands(e.Manifest.Commands)
		}
	}
	return n
}

func countCommands(cmds []vjext.Command) (n int) {
	for _, c := range cmds {
		n += 1 + countCommands(c.Commands)
	}
	return n
}

func (h *Host) flagConflict(name string, cmds []vjext.Command) (err error) {
	for _, c := range cmds {
		for _, f := range c.Flags {
			if slices.Contains(h.args.Reserved.Flags, f.Name) || (f.Short != "" && slices.Contains(h.args.Reserved.Shorts, f.Short)) {
				err = NewErr(ErrConflict, "extension", name, "command", c.Name, "flag", f.Name, "reason", "a global flag has the same name or letter")
				goto end
			}
		}
		err = h.flagConflict(name, c.Commands)
		if err != nil {
			goto end
		}
	}
end:
	return err
}

// usable reports whether this Valjean can run a program with this manifest.
func usable(m vjext.Manifest) (err error) {
	for _, hook := range m.Hooks {
		if !slices.Contains(hooks, hook) {
			err = NewErr(ErrUnknownHook, "extension", m.Name, "hook", hook, "valjean_has", strings.Join(hooks, ", "))
			goto end
		}
	}
	_, _, err = choose(m, false)
	if err != nil {
		goto end
	}
	if hasTerminal(m.Commands) {
		_, _, err = choose(m, true)
	}
end:
	return err
}

func hasTerminal(cmds []vjext.Command) bool {
	return slices.ContainsFunc(cmds, func(c vjext.Command) bool {
		return c.Terminal || hasTerminal(c.Commands)
	})
}

// choose picks how to run a program: as a plugin if it can be one, else once
// per call, each with the newest version both sides speak. A command that
// needs the terminal can only run once per call.
func choose(m vjext.Manifest, terminal bool) (proto string, version int, err error) {
	var order []string

	order = []string{vjext.PluginProtocol, vjext.ExecProtocol}
	if terminal {
		order = order[1:]
	}
	for _, p := range order {
		for _, v := range m.Protocols[p] {
			if v > version && slices.Contains(protocols[p], v) {
				proto, version = p, v
			}
		}
		if version > 0 {
			goto end
		}
	}
	if terminal && len(m.Protocols[vjext.ExecProtocol]) == 0 {
		err = NewErr(ErrNeedsTerminal, "extension", m.Name)
		goto end
	}
	err = NewErr(ErrUnsupportedVersion, "extension", m.Name, "extension_speaks", versionText(m.Protocols), "valjean_speaks", versionText(protocols))
end:
	return proto, version, err
}

func versionText(versions map[string][]int) (text string) {
	var parts []string

	for proto, vs := range versions {
		for _, v := range vs {
			parts = append(parts, fmt.Sprintf("%s v%d", proto, v))
		}
	}
	slices.Sort(parts)
	text = strings.Join(parts, ", ")
	if text == "" {
		text = "none"
	}
	return text
}
