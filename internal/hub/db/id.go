package db

import (
	"crypto/rand"

	"github.com/oklog/ulid/v2"

	"github.com/watchet-dev/watchet/internal/clock"
)

var entropy = &ulid.LockedMonotonicReader{MonotonicReader: ulid.Monotonic(rand.Reader, 0)}

// NewID returns a new monotonically generated ULID.
func NewID(c clock.Clock) string {
	return ulid.MustNew(ulid.Timestamp(c.Now()), entropy).String()
}
