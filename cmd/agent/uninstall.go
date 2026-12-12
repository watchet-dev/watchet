package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"

	"github.com/watchet-dev/watchet/internal/redact"
)

func uninstall(ctx context.Context) error {
	if os.Geteuid() != 0 {
		return errors.New("uninstall requires root")
	}
	return removeAgent("/", func(args ...string) error {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...) // #nosec G204 -- commands and arguments are fixed by removeAgent.
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s: %w: %s", args[0], err, redact.String(string(output)))
		}
		return nil
	}, user.Lookup, user.LookupGroup)
}

func removeAgent(root string, run func(...string) error, lookupUser func(string) (*user.User, error), lookupGroup func(string) (*user.Group, error)) error {
	const name = "watchet-agent"
	unit := filepath.Join(root, "etc/systemd/system/watchet-agent.service")
	installed, err := exists(unit)
	if err != nil {
		return err
	}
	dropins, err := exists(unit + ".d")
	if err != nil {
		return err
	}
	if installed {
		if err := run("systemctl", "disable", "--now", name); err != nil {
			return err
		}
		if err := os.Remove(unit); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if dropins {
		if err := os.RemoveAll(unit + ".d"); err != nil {
			return err
		}
	}
	if installed || dropins {
		if err := run("systemctl", "daemon-reload"); err != nil {
			return err
		}
	}
	for _, dir := range []string{"etc/", "var/lib/", "var/cache/"} {
		if err := os.RemoveAll(filepath.Join(root, dir, name)); err != nil {
			return err
		}
	}
	if _, err := lookupUser(name); err == nil {
		if err := run("userdel", name); err != nil {
			return err
		}
	} else if !errors.As(err, new(user.UnknownUserError)) {
		return err
	}
	if _, err := lookupGroup(name); err == nil {
		if err := run("groupdel", name); err != nil {
			return err
		}
	} else if !errors.As(err, new(user.UnknownGroupError)) {
		return err
	}
	for _, suffix := range []string{".previous", ".next", ""} {
		if err := os.Remove(filepath.Join(root, "usr/local/bin", name+suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
