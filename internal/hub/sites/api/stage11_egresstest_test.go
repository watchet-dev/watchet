//go:build egresstest

package api_test

import (
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/egress"
)

type rawView struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Host      string `json:"host"`
	Port      *int   `json:"port"`
	URL       string `json:"url"`
	Name      string `json:"name"`
	LastError string `json:"last_error"`
}

type checkView struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code"`
	Error      string `json:"error"`
}

// spaced sends a write after moving the fake clock past the write limit's refill (S11-LIM-1).
func (f fixture) spaced(method, path string, body any) *apptest.Response {
	f.h.Clock().Advance(6 * time.Second)
	return f.seed.Dev.Do(method, path, body)
}

func (f fixture) checkNow(t *testing.T, id string) checkView {
	t.Helper()
	out := make(chan *apptest.Response, 1)
	go func() { out <- f.seed.Dev.Do("POST", f.root+"/"+id+"/check-now", nil) }()
	var result *apptest.Response
	// The fake clock keeps pace with the real one: a ping check waits for replies in real time.
	f.advance(t, 0, func() bool {
		select {
		case result = <-out:
			return true
		default:
			return false
		}
	})
	if result == nil {
		t.Fatal("check now did not answer")
	}
	expect(t, result, 200, "")
	var check checkView
	result.Decode(&check)
	return check
}

func fieldCode(t *testing.T, r *apptest.Response, field string) string {
	t.Helper()
	var body struct {
		Fields map[string]struct{ Code string } `json:"fields"`
	}
	r.Decode(&body)
	return body.Fields[field].Code
}

func TestS11_TCP_1_S11_RUN_1_S11_API_1_TCPCheck(t *testing.T) {
	f := scenario(t)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("SSH-2.0-banner-canary\r\n"))
			_ = conn.Close()
		}
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	r := f.seed.Dev.Do("POST", f.root+"/test", map[string]any{"type": "tcp", "host": apptest.SiteHost, "port": port})
	expect(t, r, 200, "")
	var draft checkView
	if r.Decode(&draft); !draft.OK || len(f.h.Read(t, "SELECT id FROM sites")) != 0 {
		t.Fatalf("draft = %+v", draft)
	}
	r = f.seed.Dev.Do("POST", f.root, map[string]any{"type": "tcp", "host": apptest.SiteHost, "port": port, "interval_s": 30, "fail_threshold": 1})
	expect(t, r, 201, "")
	var site rawView
	r.Decode(&site)
	if site.Type != "tcp" || site.Host != apptest.SiteHost || site.Port == nil || *site.Port != port || site.URL != "" || site.Name != apptest.SiteHost {
		t.Fatalf("created %+v", site)
	}
	if check := f.checkNow(t, site.ID); !check.OK || check.StatusCode != 0 || check.Error != "" {
		t.Fatalf("open port = %+v", check)
	}
	_ = listener.Close()
	if check := f.checkNow(t, site.ID); check.OK || check.Error != "connect: refused" {
		t.Fatalf("closed port = %+v", check)
	}
	r = f.seed.Dev.Do("GET", f.root+"/"+site.ID, nil)
	r.Decode(&site)
	if r.Contains("banner-canary") || site.LastError != "connect: refused" {
		t.Fatalf("site after a refusal: %s", r.Body())
	}
	expect(t, f.seed.Dev.Do("GET", f.root+"?q=site-target", nil), 200, "")
	if !f.seed.Dev.Do("GET", f.root+"?q=site-target", nil).Contains(site.ID) {
		t.Fatal("the list filter does not match the host")
	}
	r = f.seed.Dev.Do("PATCH", f.root+"/"+site.ID, map[string]any{"type": "http"})
	expect(t, r, 400, "validation")
	if fieldCode(t, r, "type") != "not_allowed" {
		t.Fatalf("type change: %s", r.Body())
	}
	r = f.seed.Dev.Do("PATCH", f.root+"/"+site.ID, map[string]any{"url": "https://example.com"})
	expect(t, r, 400, "validation")
	if fieldCode(t, r, "url") != "not_allowed" {
		t.Fatalf("HTTP field on TCP: %s", r.Body())
	}
	r = f.seed.Dev.Do("POST", f.root, map[string]any{"url": "http://" + apptest.SiteHost + ":1/"})
	expect(t, r, 201, "")
	var plain rawView
	if r.Decode(&plain); plain.Type != "http" || plain.Host != "" || plain.Port != nil {
		t.Fatalf("a create without type = %+v", plain)
	}
}

func TestS11_PNG_1_S11_EGR_4_PingLoopback(t *testing.T) {
	if !egress.PingAvailable() {
		t.Skip("this machine has no unprivileged ping sockets (net.ipv4.ping_group_range)")
	}
	f := scenario(t)
	r := f.seed.Dev.Do("POST", f.root, map[string]any{"type": "ping", "host": apptest.SiteHost, "interval_s": 30, "timeout_ms": 3000})
	expect(t, r, 201, "")
	var site rawView
	r.Decode(&site)
	if site.Type != "ping" || site.Port != nil {
		t.Fatalf("created %+v", site)
	}
	if check := f.checkNow(t, site.ID); !check.OK || check.Error != "" {
		t.Fatalf("ping to loopback = %+v", check)
	}
	r = f.seed.Dev.Do("PATCH", f.root+"/"+site.ID, map[string]any{"port": 22})
	expect(t, r, 400, "validation")
	if fieldCode(t, r, "port") != "not_allowed" {
		t.Fatalf("port on ping: %s", r.Body())
	}
}

// hubAddress is an address of this machine's interfaces, which the guard counts as the hub's own.
func hubAddress(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range addrs {
		if prefix, err := netip.ParsePrefix(addr.String()); err == nil && !prefix.Addr().IsLoopback() && !prefix.Addr().IsLinkLocalUnicast() {
			return prefix.Addr().String()
		}
	}
	t.Skip("no non-loopback interface address")
	return ""
}

func TestS11_EGR_1_S11_VAL_4_SaveTimeRefusals(t *testing.T) {
	f := newScenario(t)
	own := hubAddress(t)
	refused := []string{
		"127.0.0.1", "::1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "fd00::1", "fe80::1", "100.64.0.1",
		"100.100.100.100", "169.254.169.254", "0.0.0.0", "0.1.2.3", "224.0.0.1", "ff02::1", "255.255.255.255",
		"192.0.0.1", "192.0.2.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "240.0.0.1", "2001:db8::1",
		"::ffff:10.1.2.3", "64:ff9b::a01:203", "2002:a01:203::1", "::ffff:0:a01:203", "fec0::1", own,
	}
	for _, host := range refused {
		for _, body := range []map[string]any{{"type": "tcp", "host": host, "port": 22}, {"type": "ping", "host": host}} {
			r := f.spaced("POST", f.root, body)
			if r.Status() != 400 || fieldCode(t, r, "host") != "not_allowed" {
				t.Fatalf("%v: %d %s", body, r.Status(), r.Body())
			}
		}
	}
	if len(f.h.Read(t, "SELECT id FROM sites")) != 0 {
		t.Fatal("a refused target was saved")
	}
	f.allowPrivate(t)
	for _, host := range []string{"10.1.2.3", "100.64.0.1", "192.0.2.1", "fd00::1", own} {
		for _, body := range []map[string]any{{"type": "tcp", "host": host, "port": 22}, {"type": "ping", "host": host}} {
			r := f.spaced("POST", f.root, body)
			if r.Status() == 400 && fieldCode(t, r, "type") == "ping_unavailable" {
				continue
			}
			expect(t, r, 201, "")
			var site rawView
			r.Decode(&site)
			expect(t, f.seed.Dev.Do("DELETE", f.root+"/"+site.ID, nil), 204, "")
		}
	}
	for _, host := range []string{"0.0.0.0", "255.255.255.255", "224.0.0.1", "169.254.169.254"} {
		r := f.spaced("POST", f.root, map[string]any{"type": "tcp", "host": host, "port": 22})
		if r.Status() != 400 || fieldCode(t, r, "host") != "not_allowed" {
			t.Fatalf("%s with private targets on: %s", host, r.Body())
		}
	}
}

func TestS11_EGR_3_CheckTimeRefusal(t *testing.T) {
	f := scenario(t)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	r := f.seed.Dev.Do("POST", f.root, map[string]any{"type": "tcp", "host": apptest.SiteHost, "port": port, "interval_s": 30})
	expect(t, r, 201, "")
	var site rawView
	r.Decode(&site)
	// The name resolved to an address this workspace may reach when saved; with private targets off, the same
	// name is refused at the check, before any connection.
	expect(t, f.seed.Adm.Do("PATCH", "/api/watchet/workspaces/"+f.seed.W.ID+"/limits", map[string]bool{"allow_private_targets": false},
		apptest.Confirm("workspace.limits", f.seed.W.ID)), 200, "")
	accepted := make(chan struct{}, 1)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			accepted <- struct{}{}
			_ = conn.Close()
		}
	}()
	if check := f.checkNow(t, site.ID); check.OK || check.Error != "egress: address not allowed" {
		t.Fatalf("check after the switch = %+v", check)
	}
	select {
	case <-accepted:
		t.Fatal("the refused check connected")
	default:
	}
	r = f.seed.Dev.Do("POST", f.root+"/test", map[string]any{"type": "tcp", "host": apptest.SiteHost, "port": port})
	if r.Status() != 400 || fieldCode(t, r, "host") != "not_allowed" {
		t.Fatalf("draft after the switch: %s", r.Body())
	}
}

func TestS11_LIM_1_WriteLimit(t *testing.T) {
	f := scenario(t)
	for i := range 20 {
		expect(t, f.seed.Dev.Do("POST", f.root, map[string]any{"url": "invalid " + strconv.Itoa(i)}), 400, "validation")
	}
	// Targets on a closed loopback port: nothing leaves the machine when a check runs.
	target := "http://" + apptest.SiteHost + ":1/"
	r := f.seed.Dev.Do("POST", f.root, map[string]any{"url": target})
	expect(t, r, 429, "rate_limited")
	if r.Header("Retry-After") == "" || len(f.h.Read(t, "SELECT id FROM sites")) != 0 {
		t.Fatal("the limited write had no Retry-After or was saved")
	}
	expect(t, f.seed.Dev.Do("PATCH", f.root+"/unknown", map[string]any{"name": "x"}), 429, "rate_limited")
	// Another user in another workspace has a limit of its own.
	expect(t, f.seed.Other.Do("POST", "/api/watchet/w/"+f.seed.W2.Slug+"/sites", map[string]any{"url": target}), 201, "")
	expect(t, f.seed.Dev.Do("POST", "/api/watchet/w/"+f.seed.W.Slug+"/ssl", map[string]any{"host": apptest.SiteHost, "port": 1}), 201, "")
	f.h.Clock().Advance(6 * time.Second)
	expect(t, f.seed.Dev.Do("POST", f.root, map[string]any{"url": target + "other"}), 201, "")
}
