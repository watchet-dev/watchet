package enroll

import (
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestS1_AGT_4_Enrollment(t *testing.T) {
	token := "wta_" + strings.Repeat("t", 43)
	code := "wte_" + strings.Repeat("c", 43)
	var origin string
	mode := "ok"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/watchet/agent/enroll" {
			t.Error("unexpected request")
		}
		switch mode {
		case "redirect":
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		case "bad":
			w.WriteHeader(403)
			fmt.Fprintf(w, "{\"code\":\"enroll_invalid\",\"message\":%q}", code+token)
		default:
			fmt.Fprintf(w, "{\"hub_url\":%q,\"token\":%q}", origin, token)
		}
	}))
	defer s.Close()
	origin = s.URL
	dir := t.TempDir()
	run := func() error { return enroll(t.Context(), s.URL, code, "", dir, os.Getuid(), os.Getgid()) }
	if err := run(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agent.env")
	before, _ := os.Stat(path)
	if before.Mode().Perm() != 0o640 {
		t.Fatal(before.Mode())
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(path)
	if os.SameFile(before, after) {
		t.Fatal("file was overwritten in place")
	}
	origin = "https://other.test"
	for _, m := range []string{"ok", "redirect", "bad"} {
		mode = m
		err := run()
		if err == nil || strings.Contains(err.Error(), code) || strings.Contains(err.Error(), token) {
			t.Fatal("unsafe or missing error")
		}
		if m == "bad" && !strings.HasPrefix(err.Error(), "enroll: HTTP 403 enroll_invalid: ") {
			t.Fatal(err)
		}
		info, _ := os.Stat(path)
		if !os.SameFile(info, after) {
			t.Fatal("file changed on failure")
		}
	}
}

func TestS1_AGT_4_RefusalsNameTheFix(t *testing.T) {
	code := "wte_" + strings.Repeat("c", 43)
	var sent struct {
		Code   string
		HubURL string `json:"hub_url"`
	}
	answer := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		if answer == "mismatch" {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"code":"hub_url_mismatch","hub_url":"https://hub.example.com"}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"code":"enroll_invalid"}`)
	}))
	defer s.Close()
	dir := t.TempDir()
	answer = "mismatch"
	err := enroll(t.Context(), s.URL+"/", code, "", dir, os.Getuid(), os.Getgid())
	if sent.Code != code || sent.HubURL != s.URL {
		t.Fatalf("request did not name the hub URL: %+v", sent)
	}
	if err == nil || !strings.Contains(err.Error(), "--hub-url https://hub.example.com") {
		t.Fatalf("mismatch: %v", err)
	}
	answer = "used"
	err = enroll(t.Context(), s.URL, code, "", dir, os.Getuid(), os.Getgid())
	if err == nil || !strings.Contains(err.Error(), "already used or has expired") || !strings.Contains(err.Error(), "rotate the server's token") {
		t.Fatalf("used code: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "agent.env")); !os.IsNotExist(err) {
		t.Fatal("refused enrollment wrote agent.env")
	}
}

// A hub whose certificate chains only to the CA file is reached with it, and agent.env keeps the file for run,
// restic and backup setup.
func TestS1_AGT_4_EnrollmentTrustsTheCAFile(t *testing.T) {
	token := "wta_" + strings.Repeat("t", 43)
	code := "wte_" + strings.Repeat("c", 43)
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "{\"hub_url\":%q,\"token\":%q}", "https://"+r.Host, token)
	}))
	defer s.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "hub-ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := enroll(t.Context(), s.URL, code, "", dir, os.Getuid(), os.Getgid()); err == nil {
		t.Fatal("an untrusted hub was accepted")
	}
	if err := enroll(t.Context(), s.URL, code, filepath.Join(dir, "bad\npath.pem"), dir, os.Getuid(), os.Getgid()); err == nil {
		t.Fatal("a CA path agent.env cannot hold was accepted")
	}
	if err := enroll(t.Context(), s.URL, code, ca, dir, os.Getuid(), os.Getgid()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "agent.env"))
	if err != nil || string(data) != "WATCHET_HUB_URL="+s.URL+"\nWATCHET_AGENT_TOKEN="+token+"\nWATCHET_AGENT_CA_FILE="+ca+"\n" {
		t.Fatalf("agent.env: %v %q", err, data)
	}
}
