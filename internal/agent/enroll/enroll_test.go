package enroll

import (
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
	run := func() error { return enroll(t.Context(), s.URL, code, dir, os.Getuid(), os.Getgid()) }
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
		if m == "bad" && err.Error() != "enroll: HTTP 403 enroll_invalid" {
			t.Fatal(err)
		}
		info, _ := os.Stat(path)
		if !os.SameFile(info, after) {
			t.Fatal("file changed on failure")
		}
	}
}
