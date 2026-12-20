//go:build itest

package acceptance

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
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

// TestS0_A13_DiskFailsHealthcheck covers the real process; the heartbeat cadence and its health gate are L2
// (internal/hub/app/heartbeat_test.go).
func TestS0_A13_DiskFailsHealthcheck(t *testing.T) {
	t.Parallel()
	h := hubtest.New(t, "watchet")
	h.Env = []string{"WATCHET_MIN_FREE_MB=1048576", "WATCHET_BACKUP_MIN_FREE_GB=2048"}
	h.Start()
	h.PollHealth(40*time.Second, 503)
	c := h.Client()
	if body := string(h.Do(c, "GET", api+"/health", nil).Want(t, 503, "").Body); body != "{\"ok\":false}\n" {
		t.Fatalf("anonymous health body %q, want status only", body)
	}
	var health struct {
		Components map[string]struct {
			OK     bool
			Detail string
		}
	}
	h.CreateAdmin(c)
	h.Do(c, "GET", api+"/health", nil).Want(t, 503, "").Decode(t, &health)
	if disk, found := health.Components["disk"]; !found || disk.OK || !strings.Contains(disk.Detail, "free") {
		t.Fatal("health output omitted failed disk component")
	}
	cli(t, h, "", 1, "", "healthcheck")
	h.Stop()
}
