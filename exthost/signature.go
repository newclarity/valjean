package exthost

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"

	"github.com/mikeschinkel/go-dt"
)

const (
	// SignatureExt is added to a program's name for its signature file.
	SignatureExt = ".sig"

	signatureFormat = "valjean-extension-signature"
	keyFormat       = "valjean-author-key"
	formatVersion   = 1

	// signedPrefix keeps these signatures from meaning anything elsewhere.
	signedPrefix = "valjean extension signature v1\n"

	// maxSmallFile is more than any key or signature file holds.
	maxSmallFile = 64 << 10
)

// AuthorKey is an author's public key as people see it: base64.
type AuthorKey string

// ParseAuthorKey checks a public key someone typed.
func ParseAuthorKey(s string) (key AuthorKey, err error) {
	_, err = AuthorKey(s).public()
	if err != nil {
		goto end
	}
	key = AuthorKey(s)
end:
	return key, err
}

func (k AuthorKey) public() (pub ed25519.PublicKey, err error) {
	pub, err = base64.StdEncoding.Strict().DecodeString(string(k))
	if err != nil {
		err = NewErr(ErrInvalidKey, "key", string(k), err)
		goto end
	}
	// One key has one spelling, since keys are compared as text.
	if len(pub) != ed25519.PublicKeySize || base64.StdEncoding.EncodeToString(pub) != string(k) {
		err = NewErr(ErrInvalidKey, "key", string(k), "reason", "not a 32-byte key in base64")
	}
end:
	return pub, err
}

// SignatureFile is the .sig file beside an extension's program.
type SignatureFile struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	// Key is the author's public key.
	Key AuthorKey `json:"key"`
	// SHA256 is the program's checksum in hex.
	SHA256 string `json:"sha256"`
	// Signature is the author's signature of the checksum, in base64.
	Signature []byte `json:"signature"`
}

// KeyFile holds an extension author's key pair. It is a secret.
type KeyFile struct {
	Format  string    `json:"format"`
	Version int       `json:"version"`
	Public  AuthorKey `json:"public"`
	// Private is the ed25519 seed, in base64.
	Private []byte `json:"private"`
}

// GenerateKey makes an author's key pair and writes it to a new file only its
// owner can read.
func GenerateKey(fp dt.Filepath) (key AuthorKey, err error) {
	var pub ed25519.PublicKey
	var private ed25519.PrivateKey
	var data []byte
	var f *os.File

	pub, private, err = ed25519.GenerateKey(rand.Reader)
	if err != nil {
		err = NewErr(ErrWritingKeyFile, fp.ErrKV(), err)
		goto end
	}
	key = AuthorKey(base64.StdEncoding.EncodeToString(pub))
	data, err = marshalFile(KeyFile{Format: keyFormat, Version: formatVersion, Public: key, Private: private.Seed()})
	if err != nil {
		err = NewErr(ErrWritingKeyFile, fp.ErrKV(), err)
		goto end
	}
	// O_EXCL, so a key in use can't be lost.
	f, err = fp.OpenFile(os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		err = NewErr(ErrKeyFileExists, fp.ErrKV())
		goto end
	}
	if err != nil {
		err = NewErr(ErrWritingKeyFile, fp.ErrKV(), err)
		goto end
	}
	_, err = f.Write(data)
	err = CombineErrs(AppendErr(AppendErr(nil, err), f.Close()))
	if err != nil {
		err = NewErr(ErrWritingKeyFile, fp.ErrKV(), err)
	}
end:
	return key, err
}

// Sign writes the signature file beside a program and returns its path.
func Sign(program, keyFile dt.Filepath) (sigFile dt.Filepath, err error) {
	var data []byte
	var kf KeyFile
	var private ed25519.PrivateKey
	var sig SignatureFile
	var public string

	data, err = keyFile.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingKeyFile, keyFile.ErrKV(), err)
		goto end
	}
	err = json.Unmarshal(data, &kf)
	if err != nil {
		err = NewErr(ErrReadingKeyFile, keyFile.ErrKV(), err)
		goto end
	}
	if kf.Format != keyFormat || kf.Version != formatVersion || len(kf.Private) != ed25519.SeedSize {
		err = NewErr(ErrReadingKeyFile, keyFile.ErrKV(), "reason", "not a key file valjean plugin keygen wrote")
		goto end
	}
	private = ed25519.NewKeyFromSeed(kf.Private)
	public = base64.StdEncoding.EncodeToString(private.Public().(ed25519.PublicKey))
	sig = SignatureFile{Format: signatureFormat, Version: formatVersion, Key: AuthorKey(public)}
	sig.SHA256, err = hashFile(program)
	if err != nil {
		goto end
	}
	sig.Signature = ed25519.Sign(private, []byte(signedPrefix+sig.SHA256))
	data, err = marshalFile(sig)
	if err != nil {
		err = NewErr(ErrWritingSignature, program.ErrKV(), err)
		goto end
	}
	sigFile = program + SignatureExt
	err = sigFile.WriteFile(data, 0o644)
	if err != nil {
		err = NewErr(ErrWritingSignature, sigFile.ErrKV(), err)
	}
end:
	return sigFile, err
}

// readSignature reads the signature file beside a program.
func readSignature(program dt.Filepath) (sig SignatureFile, err error) {
	var data []byte
	var fp dt.Filepath

	fp = program + SignatureExt
	data, err = readSmall(fp)
	if errors.Is(err, fs.ErrNotExist) {
		err = NewErr(ErrNoSignature, "expected", string(fp))
		goto end
	}
	if err != nil {
		err = NewErr(ErrInvalidSignature, fp.ErrKV(), err)
		goto end
	}
	err = json.Unmarshal(data, &sig)
	if err != nil {
		err = NewErr(ErrInvalidSignature, fp.ErrKV(), err)
		goto end
	}
	if sig.Format != signatureFormat || sig.Version != formatVersion {
		err = NewErr(ErrInvalidSignature, fp.ErrKV(), "reason", "not a signature file this valjean can read")
	}
end:
	return sig, err
}

// verify checks that the signature is its key's signature of a program with
// this checksum. Whether to trust the key is another question.
func (s SignatureFile) verify(sha string) (err error) {
	var pub ed25519.PublicKey

	pub, err = s.Key.public()
	if err != nil {
		goto end
	}
	if s.SHA256 != sha {
		err = NewErr(ErrInvalidSignature, "signed_sha256", s.SHA256, "program_sha256", sha)
		goto end
	}
	if !ed25519.Verify(pub, []byte(signedPrefix+sha), s.Signature) {
		err = NewErr(ErrInvalidSignature, "key", string(s.Key))
	}
end:
	return err
}

func marshalFile(v any) (data []byte, err error) {
	data, err = json.Marshal(v, jsontext.WithIndent("  "), json.Deterministic(true))
	return append(data, '\n'), err
}
