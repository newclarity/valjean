package exthost

import (
	"encoding/json/v2"
	"errors"
	"io/fs"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/mikeschinkel/go-cfgstore"
	"github.com/mikeschinkel/go-dt"
	vjext "github.com/newclarity/valjean-ext"
)

const (
	// StoreFile lists the installed extensions and trusted authors, in the
	// user's config folder. A site can't have one, so a site someone else made
	// can't install anything.
	StoreFile = dt.Filename("extensions.json")
	// ProgramsDir holds the installed programs, beside StoreFile.
	ProgramsDir = dt.PathSegment("plugins")

	storeVersion = 1
)

// Author is an extension author the user trusts.
type Author struct {
	Key   AuthorKey `json:"key"`
	Name  string    `json:"name"`
	Added time.Time `json:"added"`
}

// Installed is one registered extension.
type Installed struct {
	// Manifest is what the user approved. Its name is the extension's.
	Manifest vjext.Manifest `json:"manifest"`
	SHA256   string         `json:"sha256"`
	Author   AuthorKey      `json:"author"`
	Added    time.Time      `json:"added"`
}

// StoreData is StoreFile's content.
type StoreData struct {
	Version    int         `json:"version"`
	Authors    []Author    `json:"authors"`
	Extensions []Installed `json:"extensions"`
}

// Store is the user's installed extensions and trusted authors.
type Store struct {
	StoreData
	dir dt.DirPath
}

// OpenStore reads the store from the user's config folder. One that doesn't
// exist yet is empty.
func OpenStore(configSlug dt.PathSegment) (s *Store, err error) {
	var dir dt.DirPath

	dir, err = cfgstore.CLIConfigDir(configSlug)
	if err != nil {
		err = NewErr(ErrReadingStore, err)
		goto end
	}
	s, err = OpenStoreAt(dir)
end:
	return s, err
}

// OpenStoreAt reads the store in a folder.
func OpenStoreAt(dir dt.DirPath) (s *Store, err error) {
	var fp dt.Filepath
	var data []byte

	s = &Store{dir: dir}
	s.StoreData = StoreData{Version: storeVersion, Authors: []Author{}, Extensions: []Installed{}}
	fp = s.filepath()
	data, err = fp.ReadFile()
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
		goto end
	}
	if err != nil {
		err = NewErr(ErrReadingStore, fp.ErrKV(), err)
		goto end
	}
	err = json.Unmarshal(data, &s.StoreData)
	if err != nil {
		err = NewErr(ErrReadingStore, fp.ErrKV(), err)
		goto end
	}
	if s.Version != storeVersion {
		err = NewErr(ErrReadingStore, fp.ErrKV(), "version", s.Version, "reason", "a newer valjean wrote it")
		goto end
	}
	// The name becomes a file name, so an edited one mustn't lead elsewhere.
	for _, ext := range s.Extensions {
		err = ext.Manifest.Validate()
		if err != nil {
			err = NewErr(ErrReadingStore, fp.ErrKV(), err)
			goto end
		}
	}
end:
	return s, err
}

func (s *Store) filepath() dt.Filepath {
	return dt.FilepathJoin(s.dir, StoreFile)
}

func (s *Store) programsDir() dt.DirPath {
	return dt.DirPathJoin(s.dir, ProgramsDir)
}

// Program is where an extension's program is.
func (s *Store) Program(name string) dt.Filepath {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return dt.FilepathJoin(s.programsDir(), name)
}

func (s *Store) save() (err error) {
	var data []byte

	slices.SortFunc(s.Extensions, func(a, b Installed) int {
		return strings.Compare(a.Manifest.Name, b.Manifest.Name)
	})
	err = s.dir.MkdirAll(0o755)
	if err != nil {
		goto end
	}
	data, err = marshalFile(s.StoreData)
	if err != nil {
		goto end
	}
	err = writeAtomic(s.filepath(), data, 0o600)
end:
	if err != nil {
		err = NewErr(ErrWritingStore, s.filepath().ErrKV(), err)
	}
	return err
}

// Find returns an installed extension.
func (s *Store) Find(name string) (ext Installed, ok bool) {
	var i int

	i = s.index(name)
	if i < 0 {
		goto end
	}
	ext, ok = s.Extensions[i], true
end:
	return ext, ok
}

func (s *Store) index(name string) int {
	return slices.IndexFunc(s.Extensions, func(e Installed) bool { return e.Manifest.Name == name })
}

// Author returns a trusted author.
func (s *Store) Author(key AuthorKey) (author Author, ok bool) {
	for _, a := range s.Authors {
		if a.Key == key {
			author, ok = a, true
			break
		}
	}
	return author, ok
}

// Trust adds an author, or renames one already trusted.
func (s *Store) Trust(key AuthorKey, name string) (err error) {
	s.Authors = slices.DeleteFunc(s.Authors, func(a Author) bool { return a.Key == key })
	s.Authors = append(s.Authors, Author{Key: key, Name: name, Added: now()})
	err = s.save()
	return err
}

// Untrust removes an author none of the installed extensions are from.
func (s *Store) Untrust(key AuthorKey) (err error) {
	var ok bool

	_, ok = s.Author(key)
	if !ok {
		err = NewErr(ErrInvalidKey, "key", string(key), "reason", "not one you trust")
		goto end
	}
	for _, ext := range s.Extensions {
		if ext.Author == key {
			err = NewErr(ErrAuthorInUse, "extension", ext.Manifest.Name)
			goto end
		}
	}
	s.Authors = slices.DeleteFunc(s.Authors, func(a Author) bool { return a.Key == key })
	err = s.save()
end:
	return err
}

// Remove deletes an extension's registration, then its program.
func (s *Store) Remove(name string) (err error) {
	var i int
	var fp dt.Filepath

	i = s.index(name)
	if i < 0 {
		err = NewErr(ErrNotInstalled, "extension", name)
		goto end
	}
	s.Extensions = slices.Delete(s.Extensions, i, i+1)
	err = s.save()
	if err != nil {
		goto end
	}
	fp = s.Program(name)
	err = fp.Remove()
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		err = NewErr(ErrInstallingProgram, fp.ErrKV(), err)
	}
end:
	return err
}

func now() time.Time {
	return time.Now().UTC().Truncate(time.Second)
}
