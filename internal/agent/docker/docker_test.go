package docker

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
)

func socketServer(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "watchet-docker-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	socket := filepath.Join(dir, "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{Handler: handler, ReadHeaderTimeout: 2 * time.Second}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	go func() { _ = s.Serve(listener) }()
	return socket
}

type readingRoot struct{ tree fs.FS }

func (r *readingRoot) Open(name string) (fs.File, error) { return r.tree.Open(name) }

func TestS3_DOC_1_S3_DOC_3_S3_DOC_5_DockerAndSystemdCgroups(t *testing.T) {
	root := &readingRoot{tree: os.DirFS("../metrics/testdata/amd64/1")}
	c := clock.NewFake(time.Unix(100, 0))
	firstID := fmt.Sprintf("%064d", 1)
	secondID := fmt.Sprintf("%064d", 2)
	socket := socketServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "docker" || r.Method != "GET" || r.RequestURI != "/containers/json?all=1" {
			t.Errorf("request = %s %s on %s", r.Method, r.RequestURI, r.Host)
		}
		_, _ = fmt.Fprintf(w, `[{"Id":%q,"Names":["/web"],"Image":"nginx:1.27","State":"running"},
 {"Id":%q,"Names":["/db"],"Image":"postgres:18","State":"running"}]`, firstID, secondID)
	})
	if err := os.Chmod(socket, 0o600); err != nil {
		t.Fatal(err)
	}
	client := New(root, socket, c, nil)
	obs, first := client.Read(t.Context(), 8)
	if obs.State != "ok" || len(first) != 2 || first[0].Name != "db" ||
		first[1].Name != "web" || first[1].Image != "nginx:1.27" || first[1].State != "running" || first[1].CPU != nil {
		t.Fatalf("first observation = %+v %+v", obs, first)
	}
	root.tree = os.DirFS("../metrics/testdata/amd64/2")
	c.Advance(2 * time.Second)
	obs, second := client.Read(t.Context(), 8)
	if obs.State != "ok" || len(second) != 2 {
		t.Fatalf("second observation = %+v %+v", obs, second)
	}
	db, web := second[0], second[1]
	if web.CPU == nil || *web.CPU != 0.78125 || web.MemUsed == nil || *web.MemUsed != 125829120 ||
		web.MemLimit == nil || *web.MemLimit != 536870912 ||
		db.CPU == nil || *db.CPU != 1.5625 || db.MemLimit == nil || *db.MemLimit != 0 {
		t.Fatalf("cgroup results = %+v %+v", web, db)
	}
}

func TestS3_DOC_3_CgroupfsFallbackAndMissing(t *testing.T) {
	id := fmt.Sprintf("%064d", 3)
	missing := fmt.Sprintf("%064d", 4)
	path := "sys/fs/cgroup/docker/" + id + "/"
	root := fstest.MapFS{
		path + "cpu.stat":       {Data: []byte("usage_usec 100000\n")},
		path + "memory.current": {Data: []byte("8000\n")},
		path + "memory.stat":    {Data: []byte("inactive_file 9000\n")},
		path + "memory.max":     {Data: []byte("10000\n")},
	}
	socket := socketServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `[{"Id":%q,"Names":["/job"],"State":"running"},{"Id":%q,"Names":["/none"],"State":"running"}]`, id, missing)
	})
	c := clock.NewFake(time.Unix(100, 0))
	client := New(root, socket, c, nil)
	client.Read(t.Context(), 2)
	root[path+"cpu.stat"].Data = []byte("usage_usec 2300000\n")
	c.Advance(time.Second)
	obs, containers := client.Read(t.Context(), 2)
	if obs.State != "ok" || len(containers) != 2 {
		t.Fatalf("observation = %+v %+v", obs, containers)
	}
	job, none := containers[0], containers[1]
	if job.CPU == nil || *job.CPU != 100 || job.MemUsed == nil || *job.MemUsed != 0 || job.MemLimit == nil || *job.MemLimit != 10000 ||
		none.CPU != nil || none.MemUsed != nil || none.MemLimit != nil {
		t.Fatalf("cgroupfs results = %+v %+v", job, none)
	}
}

func TestS3_DOC_2_S3_DOC_5_DockerErrors(t *testing.T) {
	for _, tc := range []struct {
		name, errorText string
		handler         http.HandlerFunc
		mode            os.FileMode
	}{
		{"missing", "docker: socket not found", nil, 0},
		{"status", "docker: bad response", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, 0o600},
		{"oversize", "docker: bad response", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, strings.Repeat("z", 5<<20)) }, 0o600},
		{"malformed", "docker: bad response", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "[{}") }, 0o600},
		{"permission", "docker: permission denied", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "[]") }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket := filepath.Join(t.TempDir(), "missing.sock")
			if tc.handler != nil {
				socket = socketServer(t, tc.handler)
				if err := os.Chmod(socket, tc.mode); err != nil {
					t.Fatal(err)
				}
			}
			c := New(fstest.MapFS{}, socket, clock.Real(), nil)
			obs, containers := c.Read(t.Context(), 1)
			if obs.State != "unavailable" || obs.Error != tc.errorText || containers != nil {
				t.Fatalf("observation = %+v %+v", obs, containers)
			}
		})
	}
	t.Run("S3_DOC_1 timeout after 4 s", func(t *testing.T) {
		gotRequest := make(chan struct{}, 1)
		socket := socketServer(t, func(_ http.ResponseWriter, r *http.Request) {
			gotRequest <- struct{}{}
			<-r.Context().Done()
		})
		c := clock.NewFake(time.Unix(100, 0))
		client := New(fstest.MapFS{}, socket, c, nil)
		results := make(chan Observation, 1)
		go func() {
			obs, _ := client.Read(t.Context(), 1)
			results <- obs
		}()
		select {
		case <-gotRequest:
		case <-time.After(time.Second):
			t.Fatal("request did not reach the Docker socket")
		}
		c.Advance(3 * time.Second)
		select {
		case obs := <-results:
			t.Fatalf("Docker request ended before 4 s: %+v", obs)
		case <-time.After(100 * time.Millisecond):
		}
		c.Advance(time.Second)
		select {
		case obs := <-results:
			if obs.State != "unavailable" || obs.Error != "docker: timeout" {
				t.Fatalf("observation = %+v", obs)
			}
		case <-time.After(time.Second):
			t.Fatal("Docker request did not time out")
		}
	})
}

func TestS3_DOC_4_SelectionAndTruncation(t *testing.T) {
	long := strings.Repeat("é", 149) + "xy"
	payload := []map[string]any{
		{"Names": []string{"/hidden"}, "State": "unrecognized"},
		{"Names": []string{"/a" + long}, "Image": "a" + strings.Repeat("界", 110), "State": "running"},
	}
	for n := range 59 {
		state := "exited"
		if n >= 50 {
			state = "running"
		}
		payload = append(payload, map[string]any{"Names": []string{fmt.Sprintf("/c%02d", n)}, "State": state})
	}
	socket := socketServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			t.Error(err)
		}
	})
	client := New(fstest.MapFS{}, socket, clock.Real(), nil)
	obs, got := client.Read(t.Context(), 8)
	if obs.State != "ok" || !obs.Truncated || len(got) != 50 {
		t.Fatalf("observation = %+v, count %d", obs, len(got))
	}
	// Ten of the stopped ones come first, as after an update that failed; then the running ones, then the rest.
	if cut := got[10]; len(cut.Name) != 127 || !utf8.ValidString(cut.Name) || len(cut.Image) != 256 || !utf8.ValidString(cut.Image) {
		t.Fatalf("truncated lengths = %d and %d", len(cut.Name), len(cut.Image))
	}
	for i, entry := range got {
		if entry.Name == "hidden" || (i >= 10 && i < 20) != (entry.State == "running") {
			t.Fatalf("container %d = %+v", i, entry)
		}
		if i%10 != 0 && got[i-1].Name > entry.Name {
			t.Fatalf("names not sorted within state group at %d", i)
		}
	}
}

func TestS3_DOC_4_StoppedContainerStaysListed(t *testing.T) {
	states := make(map[string]string)
	for n := range 51 {
		states[fmt.Sprintf("c%02d", n)] = "running"
	}
	socket := socketServer(t, func(w http.ResponseWriter, _ *http.Request) {
		payload := []map[string]any{}
		for name, state := range states {
			payload = append(payload, map[string]any{"Names": []string{"/" + name}, "State": state})
		}
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			t.Error(err)
		}
	})
	client := New(fstest.MapFS{}, socket, clock.Real(), nil)
	gone := []string(nil)
	first := func(want ...string) {
		t.Helper()
		obs, got := client.Read(t.Context(), 1)
		if !obs.Truncated || len(got) != 50 || !slices.Equal(obs.Gone, gone) {
			t.Fatalf("observation = %+v, count %d, want gone %v", obs, len(got), gone)
		}
		for i, name := range want {
			if got[i].Name != name || got[i].State != states[name] || !got[i].Ran {
				t.Fatalf("container %d = %+v, want %s %s", i, got[i], name, states[name])
			}
		}
	}
	states["d00"] = "running"
	first("c00", "c01")
	states["c49"] = "exited"
	first("c49", "c00")
	first("c49", "c00")
	states["c10"] = "exited"
	first("c10", "c49", "c00")
	states["c49"] = "running"
	first("c49", "c10", "c00")
	delete(states, "c10")
	gone = []string{"c10"}
	first("c49", "c00", "c01")
	// An update brings it back, behind the limit without a place at the front.
	states["c10"], gone = "running", nil
	first("c10", "c49", "c00")
	delete(states, "c10")
	gone = []string{"c10"}
	first("c49", "c00", "c01")
	gone = nil
	for n := range 12 {
		states[fmt.Sprintf("c%02d", n)] = "exited"
	}
	first("c00", "c01", "c02", "c03", "c04", "c05", "c06", "c07", "c08", "c09", "c12")
	// A whole stack is removed between two samples.
	for n := range 20 {
		states[fmt.Sprintf("x%02d", n)] = "running"
	}
	first("c00")
	for n := range 12 {
		name := fmt.Sprintf("c%02d", n)
		delete(states, name)
		gone = append(gone, name)
	}
	first("c12")
}

func TestS3_DOC_4_StoppedBeforeTheAgentStarted(t *testing.T) {
	socket := socketServer(t, func(w http.ResponseWriter, _ *http.Request) {
		payload := []map[string]any{{"Names": []string{"/web"}, "State": "exited"}}
		for n := range 51 {
			payload = append(payload, map[string]any{"Names": []string{fmt.Sprintf("/c%02d", n)}, "State": "running"})
		}
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			t.Error(err)
		}
	})
	_, got := New(fstest.MapFS{}, socket, clock.Real(), nil).Read(t.Context(), 1)
	if len(got) != 50 || got[0].Name != "web" || got[0].State != "exited" || got[0].Ran {
		t.Fatalf("a stopped container is behind the limit: %d, %+v", len(got), got[0])
	}
}
