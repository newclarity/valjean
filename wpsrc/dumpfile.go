package wpsrc

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"strings"
)

var (
	// gzipMagic starts every gzip file.
	gzipMagic = []byte{0x1f, 0x8b}
	// zipMagic starts every zip file that holds something.
	zipMagic = []byte("PK\x03\x04")
	// tarMagic is at tarMagicAt in every tar file.
	tarMagic = []byte("ustar")
)

const tarMagicAt = 257

// dumpReader reads the SQL in f, which may be compressed with gzip, or be the
// one .sql file of a zip, tar or tar.gz archive, whatever its name.
func dumpReader(f *os.File) (r io.Reader, err error) {
	var br *bufio.Reader

	br = bufio.NewReader(f)
	r = br
	if startsWith(br, 0, zipMagic) {
		r, err = zippedDump(f)
		goto end
	}
	if startsWith(br, 0, gzipMagic) {
		r, err = gzip.NewReader(br)
		if err != nil {
			goto end
		}
		br = bufio.NewReader(r)
		r = br
	}
	if startsWith(br, tarMagicAt, tarMagic) {
		r, err = newTarredDump(br)
	}
end:
	return r, err
}

// startsWith reports whether the next bytes of br hold magic at an offset. A
// file too short for it doesn't.
func startsWith(br *bufio.Reader, offset int, magic []byte) bool {
	head, err := br.Peek(offset + len(magic))
	return err == nil && bytes.Equal(head[offset:], magic)
}

// isSQLFile reports whether a file of an archive is a dump, and not one of
// the "._" files that a Mac adds beside each file.
func isSQLFile(name string) bool {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	return strings.EqualFold(path.Ext(name), ".sql") && !strings.HasPrefix(name, ".")
}

// zippedDump reads the .sql file of a zip archive.
func zippedDump(f *os.File) (r io.Reader, err error) {
	var info os.FileInfo
	var zr *zip.Reader
	var found *zip.File

	info, err = f.Stat()
	if err != nil {
		goto end
	}
	zr, err = zip.NewReader(f, info.Size())
	if err != nil {
		goto end
	}
	for _, zf := range zr.File {
		if !isSQLFile(zf.Name) {
			continue
		}
		if found != nil {
			err = NewErr(ErrManySQLFiles, "first", found.Name, "second", zf.Name)
			goto end
		}
		found = zf
	}
	if found == nil {
		err = NewErr(ErrNoSQLFile)
		goto end
	}
	r, err = found.Open()
end:
	return r, err
}

// tarredDump reads the .sql file of a tar archive. It fails at the end of that
// file when the archive holds another.
type tarredDump struct {
	tr   *tar.Reader
	name string
}

func newTarredDump(r io.Reader) (d *tarredDump, err error) {
	d = &tarredDump{tr: tar.NewReader(r)}
	d.name, err = d.next()
	if errors.Is(err, io.EOF) {
		err = NewErr(ErrNoSQLFile)
	}
	return d, err
}

// next goes to the next .sql file. The error is io.EOF when there is none.
func (d *tarredDump) next() (name string, err error) {
	var header *tar.Header

	for {
		header, err = d.tr.Next()
		if err != nil {
			goto end
		}
		if header.Typeflag == tar.TypeReg && isSQLFile(header.Name) {
			name = header.Name
			goto end
		}
	}
end:
	return name, err
}

// Read implements io.Reader.
func (d *tarredDump) Read(p []byte) (n int, err error) {
	var name string

	n, err = d.tr.Read(p)
	if !errors.Is(err, io.EOF) {
		goto end
	}
	name, err = d.next()
	if err == nil {
		err = NewErr(ErrManySQLFiles, "first", d.name, "second", name)
	}
end:
	return n, err
}
