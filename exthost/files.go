package exthost

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"

	"github.com/mikeschinkel/go-dt"
)

// hashFile is a program's SHA-256 in hex.
func hashFile(fp dt.Filepath) (sha string, err error) {
	sha, err = copyFile(io.Discard, fp)
	return sha, err
}

// copyFile copies a program and returns the SHA-256 of what it copied.
func copyFile(w io.Writer, fp dt.Filepath) (sha string, err error) {
	var f *os.File

	f, err = fp.Open()
	if err != nil {
		err = NewErr(ErrReadingProgram, fp.ErrKV(), err)
		goto end
	}
	sha, err = copyHashed(w, f)
	err = CombineErrs(AppendErr(AppendErr(nil, err), f.Close()))
	if err != nil {
		err = NewErr(ErrReadingProgram, fp.ErrKV(), err)
	}
end:
	return sha, err
}

func copyHashed(w io.Writer, r io.Reader) (sha string, err error) {
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(w, h), r)
	return hex.EncodeToString(h.Sum(nil)), err
}

func readSmall(fp dt.Filepath) (data []byte, err error) {
	var f *os.File

	f, err = fp.Open()
	if err != nil {
		goto end
	}
	data, err = io.ReadAll(io.LimitReader(f, maxSmallFile))
	err = CombineErrs(AppendErr(AppendErr(nil, err), f.Close()))
end:
	return data, err
}

// writeAtomic replaces a file in one step, so a crash leaves the old one.
func writeAtomic(fp dt.Filepath, data []byte, mode os.FileMode) (err error) {
	var f *os.File
	var tmp dt.Filepath
	var errs []error

	f, err = dt.CreateTemp(fp.Dir(), "."+string(fp.Base())+"-*")
	if err != nil {
		goto end
	}
	tmp = dt.Filepath(f.Name())
	_, err = f.Write(data)
	errs = AppendErr(errs, err)
	errs = AppendErr(errs, f.Chmod(mode))
	errs = AppendErr(errs, f.Close())
	err = CombineErrs(errs)
	if err == nil {
		err = tmp.Rename(fp)
	}
	if err != nil {
		err = CombineErrs(AppendErr([]error{err}, tmp.Remove()))
	}
end:
	return err
}
