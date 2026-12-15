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
)

func TestS7_UPD_2_S7_UPD_3_S7_SRC_1_StageAndApply(t *testing.T) {
	data := []byte("candidate")
	var requests atomic.Int32
	hub := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/releases/download/v2.0.0/watchet-agent-" + arch():
			_, _ = w.Write(data)
		case "/releases/download/v2.0.0/SHA256SUMS":
			_, _ = fmt.Fprintf(w, "%x  watchet-agent-%s\n", sha256.Sum256(data), arch())
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer hub.Close()
	u := Updater{Dir: t.TempDir(), Bin: t.TempDir() + "/agent", Current: "1.0.0", Client: hub.Client()}
	if err := u.Stage(t.Context(), []byte(`{"version":"2.0.0"}`), func(any) {}); err == nil || !strings.Contains(err.Error(), "repository") {
		t.Fatal(err)
	}
	u.Origin = hub.URL
	if err := os.WriteFile(u.Bin, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{`{"version":"2.0.0","url":"evil"}`, `{"version":"2.0.0","payload":"sh"}`, `{"version":"0.1.0"}`, `{"version":"2.0.0","extra":1}`, `{"version":"2.0.0","version":"2.0.0"}`, `{"version":"../../evil"}`, `{ "version":"2.0.0"}`, `{"version":"v2.0.0"}`} {
		if u.Stage(t.Context(), []byte(args), func(any) {}) == nil {
			t.Fatal(args)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("invalid args triggered a download")
	}
	if err := u.Stage(t.Context(), []byte(`{"version":"2.0.0"}`), func(any) {}); err != nil {
		t.Fatal(err)
	}
	// The second start finds no candidate and changes nothing; restoring .previous is the shell hook's job.
	for range 2 {
		if err := u.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(u.Bin)
		previous, _ := os.ReadFile(u.Bin + ".previous")
		if string(got) != "candidate" || string(previous) != "old" {
			t.Fatalf("bin=%q previous=%q", got, previous)
		}
	}
}

func TestS7_SRC_2_InvalidDownloads(t *testing.T) {
	for _, name := range []string{"missing", "mismatch", "http", "oversize", "tampered"} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if name == "http" {
					http.Error(w, "offline", http.StatusServiceUnavailable)
					return
				}
				if !strings.HasSuffix(r.URL.Path, "/SHA256SUMS") {
					_, _ = w.Write([]byte("agent"))
					return
				}
				file := "watchet-agent-" + arch()
				switch name {
				case "missing":
					file += "-other"
				case "oversize":
					_, _ = w.Write([]byte(strings.Repeat(" ", 65537)))
				case "mismatch":
					_, _ = fmt.Fprintf(w, "%064d  %s\n", 0, file)
					return
				}
				_, _ = fmt.Fprintf(w, "%x  %s\n", sha256.Sum256([]byte("agent")), file)
			}))
			defer server.Close()
			u := Updater{Dir: t.TempDir(), Bin: t.TempDir() + "/agent", Current: "1.0.0", Origin: server.URL, Client: server.Client()}
			if err := os.WriteFile(u.Bin, []byte("old"), 0o700); err != nil {
				t.Fatal(err)
			}
			err := u.Stage(t.Context(), []byte(`{"version":"2.0.0"}`), func(any) {})
			if name == "tampered" {
				if err != nil {
					t.Fatal(err)
				}
				if err = atomicWrite(u.Dir+"/candidate", []byte("2.0.0\nevil")); err != nil {
					t.Fatal(err)
				}
				err = u.Apply(t.Context())
			}
			if err == nil {
				t.Fatal("accepted invalid release")
			}
			if b, _ := os.ReadFile(u.Bin); string(b) != "old" {
				t.Fatal("replaced old binary")
			}
		})
	}
}

func TestS7_UPD_3_ConfirmAfterReconnect(t *testing.T) {
	u := Updater{Dir: t.TempDir(), Bin: t.TempDir() + "/agent", Current: "2.0.0"}
	online := func(context.Context) (uint64, error) { return 1, nil }
	if err := u.Confirm(t.Context(), "3.0.0", online); err == nil {
		t.Fatal("rollback reported as success")
	}
	if err := u.Confirm(t.Context(), "2.0.0", func(context.Context) (uint64, error) { return 0, context.Canceled }); err == nil {
		t.Fatal("confirmed without a connection")
	}
	if _, err := os.Stat(u.Dir + "/update-ready"); !os.IsNotExist(err) {
		t.Fatal("early confirmation")
	}
	if err := u.Confirm(t.Context(), "2.0.0", online); err != nil {
		t.Fatal(err)
	}
	if ready, err := os.ReadFile(u.Dir + "/update-ready"); err != nil || string(ready) != "2.0.0" {
		t.Fatal("missing readiness marker")
	}
}
