package exthost

import (
	"errors"
)

// Errors about an extension's file, signature and registration.
var (
	ErrReadingProgram     = errors.New("reading the extension's program")
	ErrNoSignature        = errors.New("the extension is not signed: there is no .sig file beside it")
	ErrInvalidSignature   = errors.New("the signature does not match the extension's program")
	ErrInvalidKey         = errors.New("invalid author key")
	ErrUnknownAuthor      = errors.New("the extension is signed by an author you have not trusted")
	ErrAuthorChanged      = errors.New("the extension is installed from another author; remove it first to switch")
	ErrAuthorInUse        = errors.New("installed extensions are signed with this key; remove them first")
	ErrKeyFileExists      = errors.New("the key file already exists")
	ErrWritingKeyFile     = errors.New("writing the key file")
	ErrReadingKeyFile     = errors.New("reading the key file")
	ErrWritingSignature   = errors.New("writing the signature")
	ErrReadingStore       = errors.New("reading the list of installed extensions")
	ErrWritingStore       = errors.New("writing the list of installed extensions")
	ErrInstallingProgram  = errors.New("copying the extension's program")
	ErrNotInstalled       = errors.New("no extension with this name is installed")
	ErrDescribing         = errors.New("the program did not describe itself as an extension")
	ErrProgramChanged     = errors.New("the extension's program has changed since you installed it; run valjean plugin add again")
	ErrConflict           = errors.New("the extension conflicts with another command or extension")
	ErrUnsupportedVersion = errors.New("the extension and valjean share no protocol version")
	ErrUnknownHook        = errors.New("this valjean has no such hook; a newer one may")
)

// Errors while an extension runs.
var (
	ErrStarting        = errors.New("starting the extension")
	ErrCallFailed      = errors.New("the extension stopped answering")
	ErrProgramFailed   = errors.New("the extension's program failed")
	ErrCommandFailed   = errors.New("the extension's command failed")
	ErrInvalidReply    = errors.New("the extension sent a reply valjean can't read")
	ErrDisabled        = errors.New("the extension is turned off in this site's config")
	ErrNeedsTerminal   = errors.New("the command needs the terminal, which only a program that speaks valjean.exec can have")
	ErrTooManyCommands = errors.New("extensions add more commands than valjean can hold")
)
