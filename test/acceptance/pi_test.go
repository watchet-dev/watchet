//go:build itest && pimeasure

package acceptance

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/test/hubtest"
)

func TestPiSignInP95(t *testing.T) {
	h, _ := running(t)
	c := h.Client()
	samples := make([]time.Duration, 100)
	for i := range samples {
		start := time.Now()
		h.Login(c, hubtest.Email, hubtest.Password).Want(t, 200, "")
		samples[i] = time.Since(start)
		if (i+1)%10 == 0 {
			t.Logf("recorded %d of %d sign-ins", i+1, len(samples))
		}
	}
	t.Logf("sequential sign-in samples: %v", samples)
	slices.Sort(samples)
	if p95 := samples[94]; p95 > 500*time.Millisecond {
		t.Fatalf("sign-in p95 %s exceeds 500ms", p95)
	} else {
		t.Logf("sign-in p95 %s", p95)
	}
	h.Stop()
}

func TestPiAuthTiming(t *testing.T) {
	h, admin := running(t)
	w := createWorkspace(h, admin, "timing")
	const users = 10
	emails := make([]string, users)
	for i := range emails {
		emails[i] = fmt.Sprintf("sample-%d@acceptance.test", i)
		token := inviteToken(h, issueInvite(h, admin, w, hubtest.Password, emails[i], "observer"))
		h.Do(h.Client(), "POST", api+"/join/accept", joinBody(token, hubtest.Password), "X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i+1)).
			Want(t, 201, "")
	}
	measure := func(c *http.Client, email, ip string) time.Duration {
		t.Helper()
		start := time.Now()
		h.Login(c, email, "incorrect fixture password", "X-Forwarded-For", ip).Want(t, 400, "invalid_credentials")
		return time.Since(start)
	}
	known, unknown := make([]time.Duration, 50), make([]time.Duration, 50)
	c := h.Client()
	for i := range known {
		known[i] = measure(c, emails[i%users], fmt.Sprintf("198.51.100.%d", i+1))
		unknown[i] = measure(c, fmt.Sprintf("unknown-%d@acceptance.test", i), fmt.Sprintf("192.0.2.%d", i+1))
		if (i+1)%10 == 0 {
			t.Logf("recorded %d of %d timing pairs", i+1, len(known))
		}
	}
	t.Logf("known-email samples: %v", known)
	t.Logf("unknown-email samples: %v", unknown)
	slices.Sort(known)
	slices.Sort(unknown)
	existing := (known[24] + known[25]) / 2
	missing := (unknown[24] + unknown[25]) / 2
	t.Logf("known-email median %s, unknown-email median %s", existing, missing)
	if missing*5 < existing*4 || missing*5 > existing*6 {
		t.Fatal("unknown-email median differs from known-email median by more than 20%")
	}
	h.Stop()
}
