//go:build agents

package agentdist

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func TestS0_DIST_1_S0_DIST_2_S0_DIST_3_EmbeddedAgents(t *testing.T) {
	t.Parallel()
	r := httpx.NewRouter(httpx.RouterDeps{})
	Register(r, func() string { return "https://machine.test" })
	for arch, machine := range map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64, "armv7": elf.EM_ARM} {
		target := "/dl/agent/" + arch
		got := httptest.NewRecorder()
		r.ServeHTTP(got, httptest.NewRequest("GET", target, nil))
		sum := fmt.Sprintf("%x", sha256.Sum256(got.Body.Bytes()))
		check := map[string]string{
			"X-Checksum-SHA256": sum, "Content-Length": strconv.Itoa(got.Body.Len()),
			"Content-Type": "application/octet-stream", "Content-Disposition": `attachment; filename="watchet-agent"`,
			"Cache-Control": "no-cache",
		}
		if got.Code != 200 {
			t.Fatalf("%s status = %d", arch, got.Code)
		}
		file, err := elf.NewFile(bytes.NewReader(got.Body.Bytes()))
		if err != nil || file.Machine != machine {
			t.Fatalf("%s ELF mismatch: %v", arch, err)
		}
		head := httptest.NewRecorder()
		r.ServeHTTP(head, httptest.NewRequest("HEAD", target, nil))
		if head.Code != 200 || head.Body.Len() != 0 {
			t.Errorf("%s HEAD status = %d, %d bytes", arch, head.Code, head.Body.Len())
		}
		for key, want := range check {
			if got.Header().Get(key) != want || head.Header().Get(key) != want {
				t.Errorf("%s %s: GET %q, HEAD %q, want %q", arch, key, got.Header().Get(key), head.Header().Get(key), want)
			}
		}
	}
	unknown := httptest.NewRecorder()
	r.ServeHTTP(unknown, httptest.NewRequest("GET", "/dl/agent/mips", nil))
	if unknown.Code != 404 {
		t.Errorf("unknown arch: %d", unknown.Code)
	}
}

type blockedWriter struct {
	*httptest.ResponseRecorder
	started  chan<- time.Time
	release  <-chan struct{}
	deadline time.Time
}

func (w *blockedWriter) SetWriteDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func (w *blockedWriter) Write(p []byte) (int, error) {
	select {
	case <-w.release:
	default:
		w.started <- w.deadline
		<-w.release
	}
	return len(p), nil
}

func TestS0_DIST_4_DownloadLimit(t *testing.T) {
	t.Parallel()
	fake := clock.NewFake(time.Unix(100, 0))
	r := httpx.NewRouter(httpx.RouterDeps{Clock: fake})
	Register(r, func() string { return "https://machine.test" })
	started := make(chan time.Time, 4)
	release := make(chan struct{})
	var active sync.WaitGroup
	t.Cleanup(func() { close(release); active.Wait() })
	for range 4 {
		active.Go(func() {
			w := &blockedWriter{ResponseRecorder: httptest.NewRecorder(), started: started, release: release}
			r.ServeHTTP(w, httptest.NewRequest("GET", "/dl/agent/arm64", nil))
		})
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for range 4 {
		select {
		case deadline := <-started:
			if want := fake.Now().Add(10 * time.Minute); !deadline.Equal(want) {
				t.Errorf("deadline = %v, want %v", deadline, want)
			}
		case <-timer.C:
			t.Fatal("downloads did not reach the response writer")
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/dl/agent/arm64", nil))
	if w.Code != 503 || w.Header().Get("Retry-After") != "5" || !strings.Contains(w.Body.String(), `"code":"busy"`) {
		t.Errorf("fifth download: %d %v %s", w.Code, w.Header(), w.Body)
	}
}

func TestS1_INS_1_EmbeddedInstaller(t *testing.T) {
	r := httpx.NewRouter(httpx.RouterDeps{})
	Register(r, func() string { return "https://machine.test" })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/install-agent.sh", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/x-shellscript; charset=utf-8" ||
		w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "https://machine.test") {
		t.Fatalf("installer response: %d %v", w.Code, w.Header())
	}
	for _, binary := range binaries {
		if !strings.Contains(w.Body.String(), binary.sha256) {
			t.Fatal("installer missing embedded checksum")
		}
	}
}
