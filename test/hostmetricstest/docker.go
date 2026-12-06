//go:build itest || memtest

package hostmetricstest

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type Docker struct {
	Path   string
	mu     sync.Mutex
	states map[string]string
	server *http.Server
}

func StartDocker(t *testing.T) *Docker {
	t.Helper()
	d := &Docker{Path: filepath.Join(t.TempDir(), "docker.sock")}
	l, err := net.Listen("unix", d.Path)
	if err != nil {
		t.Fatal(err)
	}
	d.server = &http.Server{Handler: http.HandlerFunc(d.serve), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = d.server.Serve(l) }()
	t.Cleanup(d.Refuse)
	return d
}

func (d *Docker) Set(states map[string]string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.states = states
}

func (d *Docker) Refuse() { _ = d.server.Close() }

func (d *Docker) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/containers/json") {
		http.NotFound(w, r)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	type container struct {
		ID, Image, State string
		Names            []string
	}
	names := make([]string, 0, len(d.states))
	for name := range d.states {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]container, 0, len(names))
	for i, name := range names {
		out = append(out, container{fmt.Sprintf("%064x", i+1), "fixture.local/image", d.states[name], []string{"/" + name}})
	}
	_ = json.NewEncoder(w).Encode(out)
}
