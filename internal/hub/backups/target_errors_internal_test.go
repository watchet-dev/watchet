package backups

import (
	"net/url"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/egress"
)

// An address the hub itself refuses to contact is no sign that the storage is gone: the 24 hours after which a change
// starts empty repositories do not run (S14-TGT-13).
func TestS14_TGT_13_RefusedAddressIsNotUnreadable(t *testing.T) {
	for err, class := range map[error]string{
		egress.ErrNotAllowed:       "old_blocked",
		egress.ErrAddressesUnknown: "old_failed",
	} {
		failed := &storageError{old: true, err: &url.Error{Op: "Get", URL: "https://s3.example.com", Err: err}}
		if got := applyErrorClass(failed); got != class || failed.unreadable() {
			t.Errorf("%v: class %q, unreadable %v", err, got, failed.unreadable())
		}
	}
}
