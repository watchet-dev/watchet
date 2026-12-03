//go:build memtest

package memtest

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/test/hubtest"
)

const mb = 1_000_000

func idleHub(t *testing.T, artifact string) (*hubtest.Hub, int64) {
	t.Helper()
	h := hubtest.New(t, artifact)
	h.StartReady(3 * time.Second)
	c := h.Client()
	h.CreateAdmin(c)
	return idle(t, h, c)
}

// idle loads the SPA once, waits 60 s and reads the hub's RSS.
func idle(t *testing.T, h *hubtest.Hub, c *http.Client) (*hubtest.Hub, int64) {
	t.Helper()
	h.Do(c, "GET", "/", nil).Want(t, 200, "")
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for step := 1; step <= 4; step++ {
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-ticker.C:
			t.Logf("idle %ds", step*15)
		}
	}
	return h, readRSS(t, h.PID())
}

func readRSS(t *testing.T, pid int) int64 {
	t.Helper()
	rss, err := residentBytes(pid)
	if err != nil {
		t.Fatal(err)
	}
	return rss
}

func residentBytes(pid int) (int64, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "VmRSS:" && fields[2] == "kB" {
			kb, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil || kb <= 0 {
				return 0, errors.New("invalid process VmRSS")
			}
			return kb * 1024, nil
		}
	}
	return 0, errors.New("process status lacks VmRSS")
}

func peakDuring(t *testing.T, pid int, work func() error) int64 {
	t.Helper()
	peak := readRSS(t, pid)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	done := make(chan error, 1)
	go func() { done <- work() }()
	for {
		peak = max(peak, readRSS(t, pid))
		select {
		case <-ticker.C:
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return max(peak, readRSS(t, pid))
		}
	}
}

func TestS0_1_Idle(t *testing.T) {
	t.Parallel()
	h, rss := idleHub(t, "watchet")
	t.Logf("%s idle RSS %d bytes", runtime.GOARCH, rss)
	if rss > 60*mb {
		t.Fatalf("idle RSS %d exceeds %d", rss, 60*mb)
	}
	h.Stop()
}

func TestS0_1_Signin(t *testing.T) {
	t.Parallel()
	h, _ := idleHub(t, "watchet")
	var clients [10]*http.Client
	for i := range clients {
		clients[i] = h.Client()
	}
	peak := peakDuring(t, h.PID(), func() error {
		ready, start := make(chan struct{}, len(clients)), make(chan struct{})
		results := make(chan error, len(clients))
		for index, client := range clients {
			go func() {
				ready <- struct{}{}
				<-start
				r, err := h.Request(t.Context(), client, "POST", hubtest.API+"/auth/login",
					map[string]string{"email": hubtest.Email, "password": hubtest.Password},
					"X-Forwarded-For", fmt.Sprintf("192.0.2.%d", index+1))
				if err == nil && r.Status != 200 {
					err = fmt.Errorf("parallel sign-in returned %d %s", r.Status, r.Code())
				}
				results <- err
			}()
		}
		for range clients {
			<-ready
		}
		close(start)
		var result error
		for range clients {
			result = errors.Join(result, <-results)
		}
		return result
	})
	t.Logf("%s sign-in peak RSS %d bytes", runtime.GOARCH, peak)
	if peak > 100*mb {
		t.Fatalf("sign-in RSS %d exceeds %d", peak, 100*mb)
	}
	h.Stop()
}

func TestS0_2_Download(t *testing.T) {
	t.Parallel()
	h, idle := idleHub(t, "watchet-agents")
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := &net.Dialer{}
			conn, err := d.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			// Keep socket backpressure without making the larger agent hit
			// the request deadline on the Pi's loopback interface.
			if err := conn.(*net.TCPConn).SetReadBuffer(64 << 10); err != nil {
				_ = conn.Close()
				return nil, err
			}
			return conn, nil
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second}
	peak := peakDuring(t, h.PID(), func() error {
		req, err := http.NewRequestWithContext(t.Context(), "GET", h.Origin+"/dl/agent/arm64", nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != 200 {
			return fmt.Errorf("download returned %d", resp.StatusCode)
		}
		hash := sha256.New()
		n, err := io.Copy(hash, resp.Body)
		if err != nil {
			return err
		}
		if n != resp.ContentLength || fmt.Sprintf("%x", hash.Sum(nil)) != resp.Header.Get("X-Checksum-SHA256") {
			return errors.New("download length or checksum mismatch")
		}
		return nil
	})
	t.Logf("%s download idle RSS %d bytes, peak RSS %d bytes", runtime.GOARCH, idle, peak)
	if peak > idle+10*mb {
		t.Fatalf("download RSS increase %d exceeds %d", peak-idle, 10*mb)
	}
	h.Stop()
}
