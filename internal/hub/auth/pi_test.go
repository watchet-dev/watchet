//go:build pimeasure

package auth

import (
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

func TestPiArgon2Median(t *testing.T) {
	hash := newPasswords(clock.Real(), nil)
	var durations [20]time.Duration
	for i := range durations {
		start := time.Now()
		if _, err := hash.Hash(t.Context(), "Pi benchmark fixture password"); err != nil {
			t.Fatal(err)
		}
		durations[i] = time.Since(start)
		if (i+1)%5 == 0 {
			t.Logf("recorded %d of %d hashes", i+1, len(durations))
		}
	}
	t.Logf("Argon2id parameters memory_kib=%d passes=%d threads=%d", currentParameters.memory, currentParameters.passes, currentParameters.threads)
	t.Logf("raw durations: %v", durations)
	slices.Sort(durations[:])
	median := (durations[9] + durations[10]) / 2
	t.Logf("median %s", median)
	if median > 250*time.Millisecond {
		t.Fatal("median exceeds 250ms")
	}
}
