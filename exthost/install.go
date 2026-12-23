package exthost

import (
	"context"
	"encoding/json/v2"
	"os"

	"github.com/mikeschinkel/go-dt"
	vjext "github.com/newclarity/valjean-ext"
)

// Candidate is a program checked and ready to install.
type Candidate struct {
	Installed
	// AuthorName is what the user called the author.
	AuthorName string
	// Replaces is the version installed now, or empty.
	Replaces string
	host     *Host
	// program is the copy that was checked, which is what gets installed.
	program dt.Filepath
}

// Check copies a program, verifies the copy's signature and asks it for its
// manifest. Nothing runs before the signature is good and from an author the
// user trusts. Call Install or Discard on the result.
func (h *Host) Check(ctx context.Context, file dt.Filepath) (c *Candidate, err error) {
	var sig SignatureFile
	var author Author
	var old Installed
	var others *Host
	var ok bool

	c = &Candidate{host: h}
	_, err = h.Store()
	if err != nil {
		goto end
	}
	sig, err = readSignature(file)
	if err != nil {
		goto end
	}
	c.program, c.SHA256, err = h.args.Store.copyIn(file)
	if err != nil {
		goto end
	}
	err = sig.verify(c.SHA256)
	if err != nil {
		goto end
	}
	author, ok = h.args.Store.Author(sig.Key)
	if !ok {
		err = NewErr(ErrUnknownAuthor, "key", string(sig.Key), "to_trust_it",
			"check the key on the author's own site, then run: valjean plugin trust --name <author> "+string(sig.Key))
		goto end
	}
	c.Author, c.AuthorName, c.Added = sig.Key, author.Name, now()
	c.Manifest, err = h.describe(ctx, c.program, c.SHA256)
	if err != nil {
		goto end
	}
	old, ok = h.args.Store.Find(c.Manifest.Name)
	if ok {
		c.Replaces = old.Manifest.Version
	}
	if ok && old.Author != c.Author {
		err = NewErr(ErrAuthorChanged, "extension", c.Manifest.Name, "installed_key", string(old.Author), "new_key", string(c.Author))
		goto end
	}
	// An update may take the place of its old self, but of nothing else.
	others = &Host{args: h.args}
	for _, e := range h.entries {
		if e.Installed == nil || e.Manifest.Name != c.Manifest.Name {
			others.entries = append(others.entries, e)
		}
	}
	err = others.conflict(c.Manifest)
end:
	if err != nil {
		err = CombineErrs(AppendErr([]error{err}, c.Discard()))
		c = nil
	}
	return c, err
}

// copyIn copies a program into the programs folder under a temporary name.
func (s *Store) copyIn(file dt.Filepath) (tmp dt.Filepath, sha string, err error) {
	var dir dt.DirPath
	var f *os.File
	var errs []error

	dir = s.programsDir()
	err = dir.MkdirAll(0o700)
	if err != nil {
		goto end
	}
	// The name ends as the program's does, because Windows runs only .exe.
	f, err = dt.CreateTemp(dir, ".new-*"+string(file.Ext()))
	if err != nil {
		goto end
	}
	tmp = dt.Filepath(f.Name())
	sha, err = copyFile(f, file)
	errs = AppendErr(errs, err)
	errs = AppendErr(errs, f.Chmod(0o700))
	errs = AppendErr(errs, f.Close())
	err = CombineErrs(errs)
end:
	if err != nil {
		err = NewErr(ErrInstallingProgram, file.ErrKV(), err)
	}
	return tmp, sha, err
}

// describe asks a program for its manifest and checks it.
func (h *Host) describe(ctx context.Context, path dt.Filepath, sha string) (m vjext.Manifest, err error) {
	var s *execSession
	var cancel context.CancelFunc
	var out []byte

	ctx, cancel = context.WithTimeout(ctx, startTimeout)
	defer cancel()
	s = &execSession{program: program{
		name: string(path.Base()), path: path, sha: sha, env: []string{}, dir: path.Dir(), guard: h.guard,
	}}
	err = h.guard.call(ctx, func(ctx context.Context) (err error) {
		out, err = s.exchange(ctx, vjext.DescribeVerb, vjext.HostInfo{Version: h.args.Version, Protocols: protocols, Hooks: hooks})
		return err
	})
	if err != nil {
		err = NewErr(ErrDescribing, err)
		goto end
	}
	err = json.Unmarshal(out, &m)
	if err != nil {
		err = NewErr(ErrDescribing, err)
		goto end
	}
	err = m.Validate()
	if err != nil {
		goto end
	}
	err = usable(m)
end:
	return m, err
}

// Install registers the program that was checked.
func (c *Candidate) Install() (err error) {
	var store *Store
	var i int
	var fp dt.Filepath

	store = c.host.args.Store
	fp = store.Program(c.Manifest.Name)
	err = c.program.Rename(fp)
	if err != nil {
		err = NewErr(ErrInstallingProgram, fp.ErrKV(), err)
		goto end
	}
	c.program = ""
	i = store.index(c.Manifest.Name)
	if i >= 0 {
		store.Extensions[i] = c.Installed
	}
	if i < 0 {
		store.Extensions = append(store.Extensions, c.Installed)
	}
	err = store.save()
end:
	return err
}

// Discard deletes the copy of a program that isn't to be installed.
func (c *Candidate) Discard() (err error) {
	if c.program == "" {
		goto end
	}
	err = c.program.Remove()
	c.program = ""
end:
	return err
}
