package update

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type handlerFixture struct {
	h        Handler
	requests atomic.Int32
	exits    atomic.Int32
	online   atomic.Int32
}

func newHandler(t *testing.T, current string, recovered bool) *handlerFixture {
	t.Helper()
	f := &handlerFixture{}
	data := []byte("candidate")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		if strings.HasSuffix(r.URL.Path, "/SHA256SUMS") {
			_, _ = fmt.Fprintf(w, "%x  watchet-agent-%s\n", sha256.Sum256(data), arch())
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)
	bin := t.TempDir() + "/agent"
	if err := os.WriteFile(bin, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.h = Handler{
		Updater:   Updater{Dir: t.TempDir(), Bin: bin, Current: current, Origin: server.URL, Client: server.Client()},
		Recovered: func(context.Context) bool { return recovered },
		WaitOnline: func(context.Context) (uint64, error) {
			f.online.Add(1)
			return 1, nil
		},
		Systemd: true,
		Sleep:   func(context.Context, time.Duration) error { return nil },
		Exit:    func() { f.exits.Add(1) },
	}
	return f
}

func TestS7_UPD_4_RestartConfirmsWithoutDownload(t *testing.T) {
	f := newHandler(t, "2.0.0", true)
	result, err := f.h.Run(t.Context(), []byte(`{"version":"2.0.0"}`), func(any) {})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := result.(map[string]string); !ok || got["version"] != "2.0.0" {
		t.Fatalf("result %v", result)
	}
	if f.requests.Load() != 0 || f.exits.Load() != 0 || f.online.Load() != 1 {
		t.Fatalf("requests=%d exits=%d online=%d", f.requests.Load(), f.exits.Load(), f.online.Load())
	}
	if _, err := os.Stat(f.h.Updater.Dir + "/update-ready"); err != nil {
		t.Fatal("restart was not confirmed to the start hook")
	}
}

func TestS7_UPD_3_S7_UPD_4_RolledBackRestartFails(t *testing.T) {
	f := newHandler(t, "1.0.0", true)
	if _, err := f.h.Run(t.Context(), []byte(`{"version":"2.0.0"}`), func(any) {}); err == nil {
		t.Fatal("a rolled-back update reported success")
	}
	if f.requests.Load() != 0 || f.exits.Load() != 0 {
		t.Fatalf("requests=%d exits=%d", f.requests.Load(), f.exits.Load())
	}
}

func TestS7_UPD_3_FirstDeliveryStagesAndRestarts(t *testing.T) {
	f := newHandler(t, "1.0.0", false)
	var phases []string
	_, err := f.h.Run(t.Context(), []byte(`{"version":"2.0.0"}`), func(v any) {
		phases = append(phases, v.(map[string]string)["phase"])
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.exits.Load() != 1 || strings.Join(phases, ",") != "downloading,verifying,restarting" {
		t.Fatalf("exits=%d phases=%v", f.exits.Load(), phases)
	}
	if _, err := os.Stat(f.h.Updater.Dir + "/candidate"); err != nil {
		t.Fatal("no staged candidate")
	}
}

func TestS7_SRC_1_HandlerRefusesUnsupportedInstalls(t *testing.T) {
	for name, change := range map[string]func(*Handler){
		"no repository": func(h *Handler) { h.Updater.Origin = "" },
		"not systemd":   func(h *Handler) { h.Systemd = false },
	} {
		t.Run(name, func(t *testing.T) {
			f := newHandler(t, "1.0.0", false)
			change(&f.h)
			if _, err := f.h.Run(t.Context(), []byte(`{"version":"2.0.0"}`), func(any) {}); err == nil {
				t.Fatal("update accepted")
			}
			if f.requests.Load() != 0 || f.exits.Load() != 0 {
				t.Fatalf("requests=%d exits=%d", f.requests.Load(), f.exits.Load())
			}
		})
	}
}
