//go:build itest

package acceptance

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/test/hubtest"
)

func integrityCheck(t *testing.T, dir string) {
	t.Helper()
	dbQuery(t, dir, func(ctx context.Context, q db.Querier) error {
		var result string
		if err := q.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
			return err
		}
		if result != "ok" {
			return errors.New("integrity_check failed")
		}
		return nil
	})
}

func TestS0_A8_S0_DB_8_CrashSafety(t *testing.T) {
	h, admin := running(t)
	var acknowledged []string
	for round := range 3 {
		n, err := rand.Int(rand.Reader, big.NewInt(8))
		if err != nil {
			t.Fatal(err)
		}
		written, exited := make(chan string), make(chan error, 1)
		go func() {
			defer close(written)
			for idx := range 100 {
				slug := fmt.Sprintf("crash-%d-%d", round, idx)
				resp, err := h.Request(t.Context(), admin, "POST", api+"/workspaces", map[string]string{"name": slug, "slug": slug})
				if err != nil {
					exited <- err
					return
				}
				if resp.Status != 201 {
					exited <- fmt.Errorf("unexpected status %d", resp.Status)
					return
				}
				written <- slug
			}
			exited <- nil
		}()
		for range int(n.Int64()) + 1 {
			slug, ok := <-written
			if !ok {
				t.Fatalf("write loop stopped before kill: %v", <-exited)
			}
			acknowledged = append(acknowledged, slug)
		}
		h.Kill()
		for slug := range written {
			acknowledged = append(acknowledged, slug)
		}
		var statusError interface{ Timeout() bool }
		if err := <-exited; !errors.As(err, &statusError) && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("write loop did not encounter connection failure: %v", err)
		}
		h.StartReady(3 * time.Second)
		integrityCheck(t, h.Dir)
		dbQuery(t, h.Dir, func(ctx context.Context, q db.Querier) error {
			for _, slug := range acknowledged {
				var got string
				err := q.QueryRowContext(ctx, "SELECT slug FROM workspaces WHERE slug=?", slug).Scan(&got)
				if err != nil || got != slug {
					return fmt.Errorf("lost acknowledged workspace %s: %w", slug, err)
				}
			}
			return nil
		})
		t.Logf("crash round %d preserved %d acknowledged writes", round+1, len(acknowledged))
	}
	h.Stop()
}

func TestS0_A9_S0_RUN_5_S0_RUN_6_S0_5_Shutdown(t *testing.T) {
	h, admin := running(t)
	w := createWorkspace(h, admin, "shutdown-write")
	// Keep requests flowing while the listener drains.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if _, err := h.Request(ctx, admin, "GET", api+"/me", nil); err != nil {
				return
			}
		}
	}()
	h.Stop()
	cancel()
	<-done
	info, err := os.Stat(filepath.Join(h.Dir, "watchet.db-wal"))
	if err == nil && info.Size() != 0 || err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal("WAL was not checkpointed")
	}

	h.StartReady(3 * time.Second)
	if !bytes.Contains(h.Do(admin, "GET", api+"/workspaces", nil).Want(t, 200, "").Body, []byte(w.ID)) {
		t.Fatal("acknowledged workspace lost on shutdown")
	}
	connection, err := net.DialTimeout("tcp", h.Address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	if err := connection.SetDeadline(time.Now().Add(6 * time.Second)); err != nil {
		t.Fatal(err)
	}
	// Let a JSON read remain in flight while the listener shuts down.
	_, err = fmt.Fprintf(connection,
		"POST %s/auth/login HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nContent-Type: application/json\r\nContent-Length: 100\r\nExpect: 100-continue\r\n\r\n",
		api, h.Address, h.Origin)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 100 {
		t.Fatalf("request did not enter body read: HTTP %d", resp.StatusCode)
	}
	h.Signal(syscall.SIGTERM)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(time.Second)
	defer timeout.Stop()
	for {
		probe, err := net.DialTimeout("tcp", h.Address, 100*time.Millisecond)
		if err != nil {
			break
		}
		_ = probe.Close()
		select {
		case <-ticker.C:
		case <-timeout.C:
			t.Fatal("first signal did not close listener")
		}
	}
	h.Signal(syscall.SIGTERM)
	if exit := h.Wait(time.Second); exit != 1 {
		t.Fatalf("second signal exit %d", exit)
	}
	h.StartReady(3 * time.Second)
	integrityCheck(t, h.Dir)
	h.Stop()
}

func TestS0_A13_HealthAndHeartbeat(t *testing.T) {
	t.Parallel()
	hits := make(chan time.Time, 8)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/hb-canary-") {
			t.Errorf("unexpected heartbeat request %s %s %q", r.Method, r.URL.Path, r.UserAgent())
		}
		hits <- time.Now()
		w.WriteHeader(204)
	}))
	defer sink.Close()
	h := hubtest.New(t, "watchet")
	h.Env = []string{"WATCHET_DEV=true", "WATCHET_HEARTBEAT_URL=" + sink.URL + "/hb-canary-" + rand.Text()}
	h.StartReady(3 * time.Second)
	c := h.Client()
	h.CreateAdmin(c)
	waitHit := func(limit time.Duration) time.Time {
		t.Helper()
		t.Log("waiting for scheduled heartbeat")
		timer := time.NewTimer(limit)
		defer timer.Stop()
		select {
		case hit := <-hits:
			return hit
		case <-timer.C:
			t.Fatal("heartbeat deadline exceeded")
			return time.Time{}
		}
	}
	first := waitHit(75 * time.Second)
	second := waitHit(65 * time.Second)
	if d := second.Sub(first); d < 59*time.Second || d > 61*time.Second {
		t.Fatalf("heartbeat interval = %s", d)
	}
	h.Stop()

	h.Env = append(h.Env, "WATCHET_MIN_FREE_MB=1048576", "WATCHET_BACKUP_MIN_FREE_GB=2048")
	restarted := time.Now()
	h.Start()
	h.PollHealth(40*time.Second, 503)
	var health struct {
		Components map[string]struct {
			OK     bool
			Detail string
		}
	}
	h.Do(c, "GET", api+"/health", nil).Want(t, 503, "").Decode(t, &health)
	if disk, found := health.Components["disk"]; !found || disk.OK || !strings.Contains(disk.Detail, "free") {
		t.Fatal("health output omitted failed disk component")
	}
	cli(t, h, "", 1, "", "healthcheck")
	t.Log("waiting through the first scheduled heartbeat while disk is unhealthy")
	timer := time.NewTimer(time.Until(restarted.Add(65 * time.Second)))
	defer timer.Stop()
	select {
	case <-hits:
		t.Fatal("unhealthy hub sent heartbeat")
	case <-timer.C:
	}
	h.Stop()
}

func TestS0_A17_AgentDownloads(t *testing.T) {
	h := hubtest.New(t, "watchet-agents")
	h.StartReady(3 * time.Second)
	c := h.Client()
	h.CreateAdmin(c)
	for _, spec := range []struct {
		arch    string
		machine elf.Machine
		class   elf.Class
	}{{"arm64", elf.EM_AARCH64, elf.ELFCLASS64}, {"armv7", elf.EM_ARM, elf.ELFCLASS32}, {"amd64", elf.EM_X86_64, elf.ELFCLASS64}} {
		t.Run(spec.arch, func(t *testing.T) {
			path := "/dl/agent/" + spec.arch
			r := h.Do(c, "GET", path, nil).Want(t, 200, "")
			want := fmt.Sprintf("%x", sha256.Sum256(r.Body))
			if r.Header.Get("X-Checksum-SHA256") != want {
				t.Fatal("download checksum mismatch")
			}
			f, err := elf.NewFile(bytes.NewReader(r.Body))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			if f.Machine != spec.machine || f.Class != spec.class {
				t.Fatal("wrong executable architecture")
			}
			head := h.Do(c, "HEAD", path, nil).Want(t, 200, "")
			if len(head.Body) != 0 {
				t.Fatal("HEAD returned bytes")
			}
			for _, key := range []string{"X-Checksum-SHA256", "Content-Length", "Content-Disposition", "Content-Type"} {
				if head.Header.Get(key) != r.Header.Get(key) {
					t.Errorf("HEAD and GET differ on %s", key)
				}
			}
		})
	}
	h.Stop()
}
