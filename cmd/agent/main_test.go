package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestS1_AGT_1_CLI(t *testing.T) {
	var out bytes.Buffer
	if code := execute(t.Context(), []string{"bad"}, &out, &out); code != 2 || !strings.Contains(out.String(), "usage:") {
		t.Fatal(code, out.String())
	}
	out.Reset()
	if code := execute(t.Context(), []string{"version"}, &out, &out); code != 0 || !strings.HasPrefix(out.String(), "watchet-agent ") {
		t.Fatal(code, out.String())
	}
}

func TestS1_AGT_3_Runtime(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv("GOMEMLIMIT", "")
	var limit int64
	var gc int
	tune(func(n int64) { limit = n }, func(n int) { gc = n })
	if limit != 18<<20 || gc != 50 {
		t.Fatal(limit, gc)
	}
}

func TestS8_LIC_1_LicensesCommand(t *testing.T) {
	want, err := os.ReadFile("licenses.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	if code := execute(t.Context(), []string{"licenses"}, &out, &errOut); code != 0 || errOut.Len() > 0 {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
	if out.String() != string(want) {
		t.Fatal("watchet-agent licenses does not print cmd/agent/licenses.txt")
	}
	for _, text := range []string{"MIT License", "The Go Authors", "github.com/coder/websocket"} {
		if !strings.Contains(out.String(), text) {
			t.Errorf("licenses lack %q", text)
		}
	}
}
