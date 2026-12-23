package sftp

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
)

// The failures a caller tells apart (S19-SSH-1 to S19-SSH-3). None carries the server's text (S19-SSH-6).
var (
	ErrHostKey    = errors.New("sftp: the server's host key is not the pinned one")
	ErrAlgorithms = errors.New("sftp: the server offers no SSH algorithm without SHA-1")
	ErrAuth       = errors.New("sftp: the server refused the sign-in")
	ErrNoSFTP     = errors.New("sftp: the server has no SFTP service")
	ErrDenied     = errors.New("sftp: permission denied")
	ErrFull       = errors.New("sftp: no space left on the server")
	// ErrNotFound is also fs.ErrNotExist.
	ErrNotFound = fmt.Errorf("sftp: %w", fs.ErrNotExist)
	// ErrNoSpaceInfo means the server does not tell its free space.
	ErrNoSpaceInfo = errors.New("sftp: the server does not tell its free space")

	errMalformed = errors.New("malformed packet")
	errNoAnswer  = errors.New("no answer in time")
	errClosed    = errors.New("connection closed")
	errTooMany   = fmt.Errorf("sftp: more than %d entries in a directory", maxEntries)
)

// StatusError is a refusal that has no name of its own.
type StatusError struct{ Code uint32 }

func (e *StatusError) Error() string { return fmt.Sprintf("sftp: status %d", e.Code) }

// ConnError is a connection that could not be made or was lost. It is a net.Error.
type ConnError struct{ err error }

func (e *ConnError) Error() string { return "sftp: connection: " + e.err.Error() }
func (e *ConnError) Unwrap() error { return e.err }

// Timeout reports an answer that did not come in time.
func (e *ConnError) Timeout() bool {
	var network net.Error
	return errors.Is(e.err, errNoAnswer) || errors.As(e.err, &network) && network.Timeout()
}

// Temporary completes net.Error.
func (e *ConnError) Temporary() bool { return false }

// The status codes of SFTP version 3, and the two of later versions that some servers send for a full disk.
const (
	statusOK               = 0
	statusEOF              = 1
	statusNoSuchFile       = 2
	statusPermissionDenied = 3
	statusNoSpace          = 14
	statusQuotaExceeded    = 15
)

func statusError(code uint32) error {
	switch code {
	case statusOK:
		return nil
	case statusNoSuchFile:
		return ErrNotFound
	case statusPermissionDenied:
		return ErrDenied
	case statusNoSpace, statusQuotaExceeded:
		return ErrFull
	}
	return &StatusError{Code: code}
}
