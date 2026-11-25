//go:build !agents

package agentdist

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func TestS0_DIST_3_NoEmbeddedAgents(t *testing.T) {
	t.Parallel()
	r := httpx.NewRouter(httpx.RouterDeps{})
	Register(r)
	for _, arch := range []string{"amd64", "arm64", "armv7", "mips"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/dl/agent/"+arch, nil))
		if w.Code != 404 || !strings.Contains(w.Body.String(), `"code":"not_found"`) ||
			!strings.Contains(w.Body.String(), "agent binaries are not embedded in this build; use the Docker image") {
			t.Errorf("%s: %d %s", arch, w.Code, w.Body)
		}
	}
}
