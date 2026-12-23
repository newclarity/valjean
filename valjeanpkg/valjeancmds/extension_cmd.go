package valjeancmds

import (
	"strconv"
	"strings"

	"github.com/mikeschinkel/go-cliutil"
	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean/exthost"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

// extensionOrder puts extensions' commands after Valjean's own in help.
const extensionOrder = 50

// extensionCmd is a command an extension's manifest declares.
type extensionCmd struct {
	*cliutil.CmdBase
	entry *exthost.Entry
	decl  vjext.Command
	path  []string
	word  string
	words []string
	// flags reads each declared flag's value.
	flags map[string]func() []string
}

// slot gives each extension command a Go type of its own, because cliutil
// tells commands apart by type.
type slot[T any] struct {
	*extensionCmd
}

type slotMaker func(*extensionCmd) cliutil.Command

func newSlot[T any](c *extensionCmd) cliutil.Command {
	return &slot[T]{extensionCmd: c}
}

// slotRow makes eight types out of one.
func slotRow[R any]() []slotMaker {
	return []slotMaker{
		newSlot[[0]R], newSlot[[1]R], newSlot[[2]R], newSlot[[3]R],
		newSlot[[4]R], newSlot[[5]R], newSlot[[6]R], newSlot[[7]R],
	}
}

// slots has exthost.MaxCommands types.
func slots() (makers []slotMaker) {
	for _, row := range [][]slotMaker{
		slotRow[[0]int](), slotRow[[1]int](), slotRow[[2]int](), slotRow[[3]int](),
		slotRow[[4]int](), slotRow[[5]int](), slotRow[[6]int](), slotRow[[7]int](),
	} {
		makers = append(makers, row...)
	}
	return makers
}

// RegisterExtensions registers the commands of every extension that can be
// used. Call it once, before the first run.
func RegisterExtensions(h *exthost.Host) {
	free := slots()
	for _, e := range h.Entries() {
		if e.Problem == nil {
			free = registerCommands(free, e, e.Manifest.Commands, nil)
		}
	}
}

func registerCommands(free []slotMaker, e *exthost.Entry, decls []vjext.Command, parents []string, parent ...cliutil.Command) []slotMaker {
	for i, decl := range decls {
		path := append(append([]string{}, parents...), decl.Name)
		order := i + 1
		if len(parents) == 0 {
			order += extensionOrder
		}
		build := free[0]
		free = free[1:]
		newCmd := func() cliutil.Command {
			return build(newExtensionCmd(e, decl, path, order))
		}
		cliutil.RegisterCommand(newCmd, parent...)
		free = registerCommands(free, e, decl.Commands, path, newCmd())
	}
	return free
}

func newExtensionCmd(e *exthost.Entry, decl vjext.Command, path []string, order int) (c *extensionCmd) {
	var defs []cliutil.FlagDef
	var args cliutil.CmdArgs

	c = &extensionCmd{entry: e, decl: decl, path: path, flags: map[string]func() []string{}}
	args = cliutil.CmdArgs{
		Name:        decl.Name,
		Usage:       decl.Usage,
		Description: decl.Description,
		Order:       order,
	}
	if args.Usage == "" {
		args.Usage = usage(decl, path)
	}
	for _, f := range decl.Flags {
		defs = append(defs, c.flagDef(f))
	}
	if len(defs) > 0 {
		args.FlagSets = []*cliutil.FlagSet{{Name: strings.Join(path, " "), FlagDefs: defs}}
	}
	if decl.Args != nil {
		def := &cliutil.ArgDef{Name: decl.Args.Name, Usage: decl.Args.Description, Required: decl.Args.Required}
		if decl.Args.Many {
			def.Strings = &c.words
		}
		if !decl.Args.Many {
			def.String = &c.word
		}
		args.ArgDefs = []*cliutil.ArgDef{def}
	}
	c.CmdBase = cliutil.NewCmdBase(args)
	return c
}

func usage(decl vjext.Command, path []string) (text string) {
	var names []string

	text = strings.Join(path, " ")
	if decl.Args != nil {
		arg := "<" + decl.Args.Name + ">"
		if decl.Args.Many {
			arg += "..."
		}
		if !decl.Args.Required {
			arg = "[" + arg + "]"
		}
		text += " " + arg
	}
	for _, sub := range decl.Commands {
		names = append(names, sub.Name)
	}
	if len(names) > 0 {
		text += " <" + strings.Join(names, "|") + ">"
	}
	return text
}

// flagDef declares a flag. The manifest is valid, so its default fits.
func (c *extensionCmd) flagDef(f vjext.Flag) (def cliutil.FlagDef) {
	def = cliutil.FlagDef{Name: f.Name, Usage: f.Description, Required: f.Required}
	if f.Short != "" {
		def.Shortcut = f.Short[0]
	}
	switch f.Type {
	case vjext.BoolFlag:
		def.Bool = new(bool)
		def.DefaultBool = f.Default == "true"
		c.flags[f.Name] = func() []string { return []string{strconv.FormatBool(*def.Bool)} }
	case vjext.IntFlag:
		def.Int = new(int)
		def.DefaultInt = vjext.Flags{f.Name: {f.Default}}.Int(f.Name)
		c.flags[f.Name] = func() []string { return []string{strconv.Itoa(*def.Int)} }
	case vjext.StringsFlag:
		def.Strings = new([]string)
		if f.Default != "" {
			def.DefaultStrings = []string{f.Default}
		}
		c.flags[f.Name] = func() []string { return append([]string{}, *def.Strings...) }
	default:
		def.String = new(string)
		def.DefaultString = f.Default
		c.flags[f.Name] = func() []string { return []string{*def.String} }
	}
	return def
}

// Handle runs the command, or shows its help when it has subcommands and got
// no words.
func (c *extensionCmd) Handle(args cliutil.HandleArgs) (err error) {
	var req vjext.CommandRequest

	req = vjext.CommandRequest{Command: c.path, Args: append([]string{}, c.words...), Flags: vjext.Flags{}}
	if c.word != "" {
		req.Args = []string{c.word}
	}
	if len(c.decl.Commands) > 0 && len(req.Args) == 0 {
		err = cliutil.ShowCmdHelp(args.CommandPath, args.UsageArgs())
		goto end
	}
	for name, value := range c.flags {
		req.Flags[name] = value()
	}
	err = valjean.RunExtensionCommand(valjean.ExtensionCommandArgs{
		ExtensionsArgs: extensionsArgs(args),
		Entry:          c.entry,
		Command:        c.decl,
		Request:        req,
		IO:             args.IO,
	})
end:
	return err
}
