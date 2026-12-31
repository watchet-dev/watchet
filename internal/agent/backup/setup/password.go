package setup

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

const passwordWarning = "This password is the only key to your backups. Watchet does not have it and cannot recover it. Store it in your password manager now."

var errOldRepository = errors.New(`the hub already holds backups of this server, and they open only with their old password.
Put it into a file and run setup again with --repo-password-file <file>. No new password was made.
If the old password is lost, these backups cannot be read any more: delete the server in the hub and add it anew`)

var errWrongRepoPassword = errors.New("the repository on the hub was created with another password; run setup with --repo-password-file <the old password>")

func (o Options) secretDir() string { return filepath.Join(o.Etc, "secrets") }

// hasPassword reports a repository password from an earlier setup.
func (o Options) hasPassword() bool {
	_, err := os.Stat(filepath.Join(o.secretDir(), "restic.pw"))
	return err == nil
}

func (o Options) ensurePassword(in io.Reader, supplied string, yes bool) error {
	path := filepath.Join(o.secretDir(), "restic.pw")
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var password string
	if supplied == "" {
		var random [32]byte
		if _, err := rand.Read(random[:]); err != nil {
			return err
		}
		password = base64.RawURLEncoding.EncodeToString(random[:])
	} else {
		var err error
		password, err = suppliedPassword(supplied)
		if err != nil {
			return err
		}
	}
	if err := o.writeSecret("restic.pw", password+"\n"); err != nil {
		return err
	}
	if supplied != "" {
		return o.confirmPassword()
	}
	fmt.Fprintln(o.Out, password)
	fmt.Fprintln(o.Out, passwordWarning)
	if yes {
		return nil
	}
	for range 3 {
		fmt.Fprintln(o.Out, "Enter the last four characters of the repository password")
		answer, err := scanAnswer(in)
		if err != nil {
			return errors.New("repository password was not confirmed")
		}
		if answer == password[len(password)-4:] {
			return o.confirmPassword()
		}
	}
	return errors.New("repository password was not confirmed")
}

func suppliedPassword(path string) (string, error) {
	value, err := readFile(path)
	if err != nil {
		return "", errors.New("cannot read supplied repository password")
	}
	password := strings.TrimSuffix(string(value), "\n")
	if len(password) < 20 || len(password) > 1024 || strings.ContainsFunc(password, unicode.IsControl) {
		return "", errors.New("repository password must be 20–1024 bytes without control characters")
	}
	return password, nil
}

func (o Options) confirmPassword() error {
	return o.writeSecret("restic.confirmed", o.Now().UTC().Format(time.RFC3339)+"\n")
}

func (o Options) passwordCommand(args []string) int {
	if o.UID != 0 {
		fmt.Fprintln(o.Out, "backup password requires root")
		return 1
	}
	if len(args) > 1 || len(args) == 1 && args[0] != "--confirm" {
		fmt.Fprintln(o.Out, "usage: watchet-agent backup password [--confirm]")
		return 2
	}
	password, err := readFile(filepath.Join(o.secretDir(), "restic.pw"))
	if err != nil {
		fmt.Fprintln(o.Out, "repository password file missing")
		return 1
	}
	if len(args) > 0 {
		if err := o.confirmPassword(); err != nil {
			fmt.Fprintln(o.Out, "cannot confirm repository password")
			return 1
		}
	} else {
		fmt.Fprintln(o.Out, strings.TrimSuffix(string(password), "\n"))
	}
	return 0
}

func initializeRepository(ctx context.Context, restic func(context.Context, ...string) (int, error)) error {
	code, err := restic(ctx, "cat", "config")
	if err != nil {
		return errors.New("cannot check repository")
	}
	switch code {
	case 0:
		return nil
	case 10:
		code, err := restic(ctx, "init")
		if code != 0 || err != nil {
			return errors.New("cannot initialize repository")
		}
		return nil
	case 12:
		return errWrongRepoPassword
	default:
		return fmt.Errorf("repository check exited with code %d", code)
	}
}
