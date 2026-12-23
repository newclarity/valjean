package valjeanpkg_test

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/newclarity/valjean-ext/contracttest"
	"github.com/newclarity/valjean/valjeanpkg/valjean"
)

// commandsFile describes valjean's command lines, in go-stability's format.
const commandsFile = "schemas/commands.json"

type commandsDoc struct {
	SpecVersion string         `json:"spec_version"`
	Conventions map[string]any `json:"conventions"`
	Command     commandDoc     `json:"command"`
}

type commandDoc struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Hidden      bool          `json:"hidden,omitempty"`
	Flags       []flagDoc     `json:"flags,omitempty"`
	Arguments   []argumentDoc `json:"arguments,omitempty"`
	ExitCodes   []exitCodeDoc `json:"exit_codes,omitempty"`
	Commands    []commandDoc  `json:"commands,omitempty"`
}

type flagDoc struct {
	Name        string    `json:"name"`
	Aliases     []string  `json:"aliases,omitempty"`
	Description string    `json:"description,omitempty"`
	Required    bool      `json:"required,omitempty"`
	Repeatable  bool      `json:"repeatable,omitempty"`
	Inherit     bool      `json:"subcommands_inherit,omitempty"`
	Value       *valueDoc `json:"value,omitempty"`
}

type valueDoc struct {
	Type    string `json:"type"`
	Default any    `json:"default,omitempty"`
}

type argumentDoc struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Default     any    `json:"default,omitempty"`
	Min         *int   `json:"min,omitempty"`
	Max         int    `json:"max,omitempty"`
}

type exitCodeDoc struct {
	Code        int    `json:"code"`
	Description string `json:"description"`
}

// exitCodes are the codes cliutil.ExitCode gives any command.
var exitCodes = []exitCodeDoc{
	{cliutil.ExitSuccess, "The command worked"},
	{cliutil.ExitFlagsParseError, "The command line is wrong"},
	{cliutil.ExitConfigLoadError, "The config can't be loaded, or valjean can't start"},
	{cliutil.ExitConfigParseError, "The config's values can't be used"},
	{cliutil.ExitKnownRuntimeError, "The command failed"},
}

// spyName is a command only this test has, because go-cliutil shows a run's
// commands only to the command that runs.
const spyName = "spy-on-commands"

// spied are the commands the spy saw.
var spied *cliutil.CommandSet

type spyCmd struct {
	*cliutil.CmdBase
}

func init() {
	cliutil.RegisterCommand(func() cliutil.Command {
		return &spyCmd{cliutil.NewCmdBase(cliutil.CmdArgs{Name: spyName, Usage: spyName, Hide: true})}
	})
}

func (*spyCmd) Handle(args cliutil.HandleArgs) error {
	spied = args.Runner.Commands()
	return nil
}

// commandContracts describes the registered commands, and lists the contract
// each one needs.
func commandContracts(t *testing.T) (contracts []contracttest.Contract, files map[string][]byte) {
	t.Helper()
	info := valjean.AppInfo()
	res := run(t, spyName)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	opts := valjean.NewOptions().(*valjean.Options)
	top := commandDoc{
		Name:        string(info.ExeName()),
		Description: info.Description(),
		ExitCodes:   exitCodes,
		// go-cliutil handles --help itself, so it is in no list of flags.
		Flags: []flagDoc{{Name: "--help", Description: "Show help", Inherit: true}},
	}
	for _, def := range append(opts.GlobalOptions.FlagDefs(), opts.FlagDefs()...) {
		flag := describeFlag(def)
		flag.Inherit = true
		top.Flags = append(top.Flags, flag)
	}
	for _, cmd := range spied.GetTopLevelCmds() {
		if cmd.Name() == spyName {
			continue
		}
		top.Commands = append(top.Commands, describeCommand(spied, cmd, cmd.Name()))
	}
	contracts = listContracts(top, "")
	contracts[0].Description = commandsFile
	data, err := json.MarshalIndent(commandsDoc{
		SpecVersion: "v0.1",
		Conventions: map[string]any{"value_separators": []string{" ", "="}, "flag_terminator": "--"},
		Command:     top,
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return contracts, map[string][]byte{commandsFile: append(data, '\n')}
}

func describeCommand(set *cliutil.CommandSet, cmd cliutil.Command, path string) commandDoc {
	doc := commandDoc{Name: cmd.Name(), Description: cmd.Description(), Hidden: cmd.IsHidden(), ExitCodes: exitCodes}
	for _, fs := range cmd.FlagSets() {
		for _, def := range fs.FlagDefs {
			doc.Flags = append(doc.Flags, describeFlag(def))
		}
	}
	for _, def := range cmd.ArgDefs() {
		doc.Arguments = append(doc.Arguments, describeArgument(def))
	}
	for _, sub := range set.GetSubCmds(path) {
		doc.Commands = append(doc.Commands, describeCommand(set, sub, path+"."+sub.Name()))
	}
	return doc
}

func describeFlag(def cliutil.FlagDef) flagDoc {
	doc := flagDoc{Name: "--" + def.Name, Description: def.Usage, Required: def.Required}
	if def.Shortcut != 0 {
		doc.Aliases = []string{"-" + string(rune(def.Shortcut))}
	}
	switch {
	case def.String != nil:
		doc.Value = &valueDoc{Type: "string"}
		if def.DefaultString != "" {
			doc.Value.Default = def.DefaultString
		}
	case def.Int != nil:
		doc.Value = &valueDoc{Type: "int", Default: def.DefaultInt}
	case def.Int64 != nil:
		doc.Value = &valueDoc{Type: "int", Default: def.DefaultInt64}
	case def.Strings != nil:
		doc.Repeatable = true
		doc.Value = &valueDoc{Type: "string"}
		if len(def.DefaultStrings) > 0 {
			doc.Value.Default = def.DefaultStrings
		}
	}
	return doc
}

func describeArgument(def *cliutil.ArgDef) argumentDoc {
	doc := argumentDoc{Name: def.Name, Description: def.Usage, Required: def.Required}
	if def.DefaultString != "" {
		doc.Default = def.DefaultString
	}
	if def.Strings != nil {
		least := def.MinCount
		if def.Required && least == 0 {
			least = 1
		}
		doc.Min, doc.Max = &least, def.MaxCount
		if len(def.DefaultStrings) > 0 {
			doc.Default = def.DefaultStrings
		}
	}
	return doc
}

func listContracts(cmd commandDoc, parent string) (contracts []contracttest.Contract) {
	name := cmd.Name
	if parent != "" {
		name = parent + " " + name
	}
	members := map[string]string{}
	for _, flag := range cmd.Flags {
		members[flag.Name] = "inherit"
	}
	for _, arg := range cmd.Arguments {
		members[arg.Name] = "inherit"
	}
	for _, exit := range cmd.ExitCodes {
		members["exit "+strconv.Itoa(exit.Code)] = "inherit"
	}
	contracts = append(contracts, contracttest.Contract{Kind: "command", Name: name, Members: members})
	for _, sub := range cmd.Commands {
		contracts = append(contracts, listContracts(sub, name)...)
	}
	return contracts
}
