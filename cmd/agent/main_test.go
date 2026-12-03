package main

import (
	"bytes"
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
