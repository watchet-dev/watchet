package backups

import (
	"errors"
	"net"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

// errRepositoryMissing is an initialized repository whose config or keys are not in its storage.
var errRepositoryMissing = errors.New("the repository is missing")

// hubApplyError is the class of a failure that neither storage caused.
const hubApplyError = "hub_failed"

// applyErrorTexts are the classes of a failed apply (S14-TGT-12) with their English texts, which
// internal/hub/alerttext translates. A class never carries what a storage answered: that could name an address or a
// key.
var applyErrorTexts = map[string]string{
	"old_denied":      "the current storage refused access",
	"old_missing":     "the bucket or the repository is missing in the current storage",
	"old_unreachable": "the current storage could not be reached",
	"old_blocked":     "the network rules of the workspace do not allow the address of the current storage",
	"old_failed":      "the current storage failed",
	"new_denied":      "the new storage refused access",
	"new_missing":     "the bucket or the repository is missing in the new storage",
	"new_unreachable": "the new storage could not be reached",
	"new_blocked":     "the network rules of the workspace do not allow the address of the new storage",
	"new_failed":      "the new storage failed",
	hubApplyError:     "the hub failed, see its log",
}

// storageError is a failure of the old or the new storage of a change.
type storageError struct {
	old bool
	err error
}

func oldStorage(err error) error { return &storageError{old: true, err: err} }
func newStorage(err error) error { return &storageError{err: err} }

func (e *storageError) Error() string {
	if e.old {
		return "current storage: " + e.err.Error()
	}
	return "new storage: " + e.err.Error()
}

func (e *storageError) Unwrap() error { return e.err }

func (e *storageError) reason() string {
	var network net.Error
	switch status := s3.StatusOf(e.err); {
	case errors.Is(e.err, errRepositoryMissing) || status == http.StatusNotFound:
		return "missing"
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "denied"
	case errors.Is(e.err, egress.ErrNotAllowed):
		return "blocked"
	case errors.Is(e.err, egress.ErrAddressesUnknown):
		// The hub does not know its own addresses. It comes wrapped like a lost connection, but nothing was contacted.
		return "failed"
	case errors.As(e.err, &network):
		return "unreachable"
	}
	return "failed"
}

// unreadable reports an answer or a lost connection that says the repository is out of reach: no access, not there
// or no connection. A storage that is only failing, or that the hub itself refuses to contact, is not (S14-TGT-13).
func (e *storageError) unreadable() bool {
	reason := e.reason()
	return reason == "denied" || reason == "missing" || reason == "unreachable"
}

func (e *storageError) connection() bool { return e.reason() == "unreachable" }

func applyErrorClass(err error) string {
	var failed *storageError
	if !errors.As(err, &failed) {
		return hubApplyError
	}
	if failed.old {
		return "old_" + failed.reason()
	}
	return "new_" + failed.reason()
}
