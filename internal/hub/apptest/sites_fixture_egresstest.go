//go:build egresstest

package apptest

import (
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// SitesFixture exposes persisted site observations and scheduler timing.
type SitesFixture struct{ h *Hub }

// Sites accesses the fixture's Sites service.
func (h *Hub) Sites() SitesFixture { return SitesFixture{h: h} }

// WaitResults advances the fake clock until a site has the requested number of committed rows.
func (s SitesFixture) WaitResults(t *testing.T, key string, count int) {
	t.Helper()
	id := strings.TrimPrefix(key, "site:")
	for range 100 {
		rows := s.h.Read(t, "SELECT count(*) AS n FROM site_checks WHERE site_id=?", id)
		if rows[0]["n"].(int64) >= int64(count) {
			return
		}
		s.h.Clock().Advance(250 * time.Millisecond)
		if err := clock.Real().Sleep(t.Context(), 10*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("site %s did not commit %d results", id, count)
}

// InFlight counts the checks that run now, until their results are stored.
func (s SitesFixture) InFlight() int64 {
	s.h.appMu.RLock()
	defer s.h.appMu.RUnlock()
	return s.h.app.Sites.InFlight()
}

// Drift returns the recent scheduler start drift.
func (s SitesFixture) Drift() []time.Duration {
	s.h.appMu.RLock()
	defer s.h.appMu.RUnlock()
	return s.h.app.Sites.Drift()
}
