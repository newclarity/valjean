package valjean

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/mikeschinkel/go-cliutil"
	"github.com/mikeschinkel/go-dt"
	vjext "github.com/newclarity/valjean-ext"
	"github.com/newclarity/valjean/exthost"
)

// CommandNames are the top-level commands of the public valjean, which no
// extension can use.
var CommandNames = []string{"init", "check", "convert", "conflicts", "redirects", "dns", "services", "plugin", "version", "help"}

// NewExtensions finds the extensions this run can use. reserved adds to
// CommandNames.
func NewExtensions(version string, reserved ...string) *exthost.Host {
	var args exthost.Args
	var opts *Options

	args = exthost.Args{
		Compiled: vjext.Registered(),
		Version:  version,
		Reserved: exthost.Reserved{Commands: append(reserved, CommandNames...)},
	}
	args.Store, args.StoreErr = exthost.OpenStore(ConfigSlug)
	if args.StoreErr != nil {
		args.Store = nil
	}
	// --version isn't an option of a command, so the list below lacks it.
	args.Reserved.Flags = append(args.Reserved.Flags, "version")
	opts = NewOptions().(*Options)
	for _, def := range append(opts.GlobalOptions.FlagDefs(), opts.FlagDefs()...) {
		args.Reserved.Flags = append(args.Reserved.Flags, def.Name)
		if def.Shortcut != 0 {
			args.Reserved.Shorts = append(args.Reserved.Shorts, string(rune(def.Shortcut)))
		}
	}
	return exthost.New(args)
}

// ExtensionsArgs is what the plugin commands need.
type ExtensionsArgs struct {
	Context context.Context
	Options *Options
	Config  *Config
	Writer  cliutil.Writer
	Input   io.Reader
}

// AddExtension checks a program, shows what it is and needs, and installs it
// once the user agrees.
func AddExtension(args ExtensionsArgs, file string, yes bool) (err error) {
	var fp dt.Filepath
	var c *exthost.Candidate

	fp, err = AbsFilepath(file)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", file, err)
		goto end
	}
	c, err = args.Options.Extensions.Check(args.Context, fp)
	if err != nil {
		goto end
	}
	describeCandidate(args.Writer, c)
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: not installed\n")
		err = c.Discard()
		goto end
	}
	if !yes && !confirm(args, "Install it?") {
		args.Writer.Printf("not installed\n")
		err = c.Discard()
		goto end
	}
	err = c.Install()
	if err != nil {
		goto end
	}
	args.Writer.Printf("installed %s %s\n", c.Manifest.Name, c.Manifest.Version)
end:
	return err
}

func describeCandidate(w cliutil.Writer, c *exthost.Candidate) {
	w.Printf("%s %s: %s\n", c.Manifest.Name, c.Manifest.Version, c.Manifest.Description)
	if c.Replaces != "" {
		w.Printf("  replaces %s\n", c.Replaces)
	}
	w.Printf("  signed by %s, an author you trust\n", c.AuthorName)
	describeManifest(w, c.Manifest)
	w.Printf("It will run as a program with your permissions. Valjean shows what the author says it needs, but can't hold it to that.\n")
}

func describeManifest(w cliutil.Writer, m vjext.Manifest) {
	if len(m.Shortcodes) > 0 {
		w.Printf("  converts shortcodes: %s\n", strings.Join(m.Shortcodes, ", "))
	}
	if len(m.Commands) > 0 {
		w.Printf("  adds commands: %s\n", strings.Join(commandNames(m.Commands), ", "))
	}
	if m.Needs.Network != "" {
		w.Printf("  goes online: %s\n", m.Needs.Network)
	}
	if m.Needs.Site != "" {
		w.Printf("  uses the site's files: %s\n", m.Needs.Site)
	}
	for _, need := range m.Needs.Env {
		w.Printf("  reads $%s: %s\n", need.Name, need.Reason)
	}
}

func commandNames(cmds []vjext.Command) (names []string) {
	var name string

	for _, c := range cmds {
		name = c.Name
		if len(c.Commands) > 0 {
			name += " (" + strings.Join(commandNames(c.Commands), ", ") + ")"
		}
		names = append(names, name)
	}
	return names
}

// confirm asks a yes-or-no question. No answer means no.
func confirm(args ExtensionsArgs, question string) (yes bool) {
	var answer string
	var err error

	if args.Input == nil {
		goto end
	}
	// Even under --quiet the user must see what they are asked.
	args.Writer.Loud().Printf("%s [y/N] ", question)
	answer, err = bufio.NewReader(args.Input).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		goto end
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	yes = answer == "y" || answer == "yes"
end:
	return yes
}

// ListExtensions prints every extension, compiled in or installed, then the
// authors the user trusts.
func ListExtensions(args ExtensionsArgs) (err error) {
	var store *exthost.Store
	var settings exthost.Settings
	var state string

	store, err = args.Options.Extensions.Store()
	if err != nil {
		goto end
	}
	settings = args.Config.Extensions.Settings()
	if len(args.Options.Extensions.Entries()) == 0 {
		args.Writer.Printf("no extensions\n")
	}
	for _, e := range args.Options.Extensions.Entries() {
		state = ""
		if settings.Off(e.Manifest.Name) {
			state = ", off for this site"
		}
		args.Writer.Printf("%s %s (%s%s): %s\n", e.Manifest.Name, e.Manifest.Version, e.Delivery(), state, e.Manifest.Description)
		describeManifest(args.Writer, e.Manifest)
		if e.Problem != nil {
			args.Writer.Printf("  can't be used: %v\n", e.Problem)
		}
	}
	for _, a := range store.Authors {
		args.Writer.Printf("trusted author %s: %s\n", a.Name, a.Key)
	}
end:
	return err
}

// RemoveExtension uninstalls an extension.
func RemoveExtension(args ExtensionsArgs, name string) (err error) {
	var store *exthost.Store
	var ok bool

	store, err = args.Options.Extensions.Store()
	if err != nil {
		goto end
	}
	_, ok = store.Find(name)
	if !ok {
		err = NewErr(exthost.ErrNotInstalled, "extension", name)
		goto end
	}
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: %s not removed\n", name)
		goto end
	}
	err = store.Remove(name)
	if err != nil {
		goto end
	}
	args.Writer.Printf("removed %s\n", name)
end:
	return err
}

// TrustAuthor lets the user install extensions signed with a key.
func TrustAuthor(args ExtensionsArgs, key, name string) (err error) {
	var store *exthost.Store
	var k exthost.AuthorKey

	store, err = args.Options.Extensions.Store()
	if err != nil {
		goto end
	}
	k, err = exthost.ParseAuthorKey(key)
	if err != nil {
		goto end
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }) {
		err = NewErr(ErrAuthorName)
		goto end
	}
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: %s not trusted\n", name)
		goto end
	}
	err = store.Trust(k, name)
	if err != nil {
		goto end
	}
	args.Writer.Printf("trusting extensions signed by %s\n", name)
end:
	return err
}

// UntrustAuthor takes that back.
func UntrustAuthor(args ExtensionsArgs, key string) (err error) {
	var store *exthost.Store

	store, err = args.Options.Extensions.Store()
	if err != nil {
		goto end
	}
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: nothing changed\n")
		goto end
	}
	err = store.Untrust(exthost.AuthorKey(key))
	if err != nil {
		goto end
	}
	args.Writer.Printf("no longer trusting %s\n", key)
end:
	return err
}

// GenerateAuthorKey makes an extension author's key pair.
func GenerateAuthorKey(args ExtensionsArgs, file string) (err error) {
	var fp dt.Filepath
	var key exthost.AuthorKey

	fp, err = AbsFilepath(file)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", file, err)
		goto end
	}
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: nothing written\n")
		goto end
	}
	key, err = exthost.GenerateKey(fp)
	if err != nil {
		goto end
	}
	args.Writer.Printf("wrote %s; keep it secret and backed up\n", fp)
	args.Writer.Printf("your public key, for your users: %s\n", key)
end:
	return err
}

// SignExtension writes the signature file beside a program.
func SignExtension(args ExtensionsArgs, program, keyFile string) (err error) {
	var fp, key, sig dt.Filepath

	fp, err = AbsFilepath(program)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", program, err)
		goto end
	}
	key, err = AbsFilepath(keyFile)
	if err != nil {
		err = NewErr(ErrInvalidPath, "path", keyFile, err)
		goto end
	}
	if args.Options.DryRun() {
		args.Writer.Printf("dry run: nothing written\n")
		goto end
	}
	sig, err = exthost.Sign(fp, key)
	if err != nil {
		goto end
	}
	args.Writer.Printf("wrote %s\n", sig)
end:
	return err
}

// ExtensionCommandArgs is what an extension's command needs.
type ExtensionCommandArgs struct {
	ExtensionsArgs
	Entry   *exthost.Entry
	Command vjext.Command
	Request vjext.CommandRequest
	IO      dt.StdIO
}

// RunExtensionCommand runs a command an extension adds.
func RunExtensionCommand(args ExtensionCommandArgs) (err error) {
	var dir dt.DirPath
	var name string
	var in io.Reader

	name = args.Entry.Manifest.Name
	if args.Config.Extensions.Settings().Off(name) {
		err = NewErr(exthost.ErrDisabled, "extension", name)
		goto end
	}
	dir, err = args.Options.SiteDir()
	if err != nil {
		err = NewErr(ErrInvalidSiteDir, "site", args.Options.Site, err)
		goto end
	}
	args.Request.SiteDir = string(dir)
	args.Request.DryRun = args.Options.DryRun()
	args.Request.Force = args.Options.Force()
	args.Request.Quiet = args.Options.Quiet()
	args.Request.Verbosity = int(args.Options.Verbosity())
	in = args.IO.Input()
	if in == nil {
		in = strings.NewReader("")
	}
	err = args.Options.Extensions.RunCommand(args.Context, args.Entry, args.Command, args.Request,
		vjext.CommandIO{Stdin: in, Stdout: args.IO.Output(), Stderr: args.IO.ErrOut()})
	if errors.Is(err, exthost.ErrCommandFailed) {
		err = fmt.Errorf("%w: %w", cliutil.ErrOmitUserNotify, err)
	}
end:
	return err
}
