package main

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func TestS1_AGT_15_UninstallIsScopedAndRepeatable(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"etc/watchet", "etc/watchet-agent", "var/lib/watchet-agent", "var/cache/watchet-agent", "etc/systemd/system/watchet-agent.service.d", "usr/local/bin", "usr/local/lib/watchet-agent"} {
		if err := os.MkdirAll(filepath.Join(root, path), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"usr/local/bin/watchet-agent", "usr/local/bin/watchet-agent.previous", "usr/local/bin/.watchet-agent.next.tmp-123", "etc/systemd/system/watchet-agent.service", "etc/watchet/canary", "usr/local/lib/watchet-agent/restic"} {
		if err := os.WriteFile(filepath.Join(root, path), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	exists := map[string]bool{"user": true, "group": true}
	run := func(args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		switch args[0] {
		case "userdel":
			exists["user"] = false
		case "groupdel":
			exists["group"] = false
		}
		return nil
	}
	lookupUser := func(name string) (*user.User, error) {
		if name != "watchet-agent" {
			t.Fatal(name)
		}
		if exists["user"] {
			return &user.User{}, nil
		}
		return nil, user.UnknownUserError(name)
	}
	lookupGroup := func(name string) (*user.Group, error) {
		if name != "watchet-agent" {
			t.Fatal(name)
		}
		if exists["group"] {
			return &user.Group{}, nil
		}
		return nil, user.UnknownGroupError(name)
	}
	for range 2 {
		if err := removeAgent(root, run, lookupUser, lookupGroup); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(calls, ","); got != "systemctl disable --now watchet-agent,systemctl daemon-reload,userdel watchet-agent,groupdel watchet-agent" {
		t.Fatal(got)
	}
	for _, path := range []string{"etc/watchet/canary", "usr/local/lib/watchet-agent/restic"} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"usr/local/bin/watchet-agent", "usr/local/bin/watchet-agent.previous", "usr/local/bin/.watchet-agent.next.tmp-123", "etc/systemd/system/watchet-agent.service", "etc/systemd/system/watchet-agent.service.d", "etc/watchet-agent", "var/lib/watchet-agent", "var/cache/watchet-agent"} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Fatal(path, err)
		}
	}
}
