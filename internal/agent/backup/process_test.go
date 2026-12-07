package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// Debian and Ubuntu install psql and pg_dump as symlinks to pg_wrapper, which
// picks the real client from the name it was invoked by.
func TestS5_DMP_1_LocalToolRunsThroughItsSymlink(t *testing.T) {
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "pg_wrapper")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nbasename \"$0\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../pg_wrapper", filepath.Join(bin, "pg_dump")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code, err := LocalCommand{Argv: []string{"pg_dump"}, Search: bin, Env: []string{"PATH=/usr/bin:/bin"}, Stdout: &out}.Run(t.Context())
	if err != nil || code != 0 {
		t.Fatalf("run: code %d, %v", code, err)
	}
	if got := out.String(); got != "pg_dump\n" {
		t.Fatalf("wrapper saw %q, want pg_dump", got)
	}
}
