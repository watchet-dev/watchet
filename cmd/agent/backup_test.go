package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

func TestS5_WIRE_3_BackupNeedsResticAndItsInstall(t *testing.T) {
	dir := t.TempDir()
	options := backup.Options{Restic: filepath.Join(dir, "restic"), Etc: filepath.Join(dir, "etc")}
	check := func(want bool) {
		t.Helper()
		got, err := backupInstalled(options)
		if err != nil || got != want {
			t.Fatalf("backupInstalled = %v, %v; want %v", got, err, want)
		}
	}
	check(false)
	if err := os.WriteFile(options.Restic, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	// A restic kept by an uninstall does not enable backups on a plain reinstall.
	check(false)
	if err := os.MkdirAll(filepath.Join(options.Etc, "secrets"), 0o750); err != nil {
		t.Fatal(err)
	}
	check(true)
	if os.Geteuid() != 0 {
		if err := os.Chmod(options.Etc, 0o000); err != nil {
			t.Fatal(err)
		}
		// An unreachable folder belongs to another install: no backups, and no error that stops the agent.
		check(false)
		if err := os.Chmod(options.Etc, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(options.Restic, 0o644); err != nil {
		t.Fatal(err)
	}
	check(false)
}
