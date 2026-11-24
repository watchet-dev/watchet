package cli

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

func (c command) user(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "list" {
		return c.maintenance(false, func() error {
			return db.Inspect(ctx, c.path(), c.listUsers)
		})
	}
	if len(args) < 2 || len(args) > 3 {
		return errUsage
	}
	verb := args[0]
	stdin := len(args) == 3
	if stdin && (verb != "reset-password" || args[2] != "--password-stdin") {
		return errUsage
	}
	switch verb {
	case "reset-password", "make-admin", "disable":
	default:
		return errUsage
	}
	email, ok := auth.NormalizeEmail(args[1])
	if !ok {
		return errors.New("invalid email address")
	}
	return c.maintenance(false, func() error {
		return c.writer(ctx, func(d *db.DB) error {
			return c.updateUser(ctx, d, verb, email, stdin)
		})
	})
}

func (c command) listUsers(ctx context.Context, q db.Querier) error {
	after := ""
	for {
		items, err := users.AdminList(ctx, q, after, 200)
		if err != nil {
			return err
		}
		for _, u := range items {
			if _, err := fmt.Fprintf(c.output, "%s\t%s\t%t\t%t\t%d\n", u.Email, u.Name, u.IsAdmin, u.Disabled, u.Created); err != nil {
				return err
			}
			after = u.Email
		}
		if len(items) < 200 {
			return nil
		}
	}
}

func (c command) updateUser(ctx context.Context, d *db.DB, verb, email string, stdin bool) error {
	var password, hash string
	if verb == "reset-password" {
		var err error
		password, err = c.newPassword(stdin)
		if err != nil {
			return err
		}
		service, err := auth.New(ctx, d, c.clock, c.log)
		if err != nil {
			return err
		}
		hash, err = service.HashPassword(ctx, password)
		if err != nil {
			return err
		}
	}
	err := d.Write(ctx, func(tx *db.Tx) error {
		u, err := users.ByEmail(ctx, tx, email)
		if errors.Is(err, db.ErrNotFound) {
			return errors.New("user not found")
		}
		if err != nil {
			return err
		}
		entry, err := changeUser(ctx, tx, u, verb, hash)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, entry)
	})
	if err != nil {
		return err
	}
	if verb == "reset-password" && !stdin {
		_, err = fmt.Fprintln(c.output, password)
	} else {
		_, err = fmt.Fprintln(c.output, "User updated")
	}
	return err
}

type sessionsRevoked struct {
	Count int64 `json:"sessions_revoked"`
}

func changeUser(ctx context.Context, tx *db.Tx, u users.User, verb, hash string) (access.Entry, error) {
	entry := access.Entry{Actor: "cli", TargetType: "user", TargetID: u.ID}
	switch verb {
	case "make-admin":
		entry.Action = "user.make_admin"
		entry.Meta = sessionsRevoked{}
		return entry, users.SetAdmin(ctx, tx, u.ID, true)
	case "reset-password":
		entry.Action = "user.reset_password"
		if err := users.SetPassword(ctx, tx, u.ID, hash); err != nil {
			return entry, err
		}
	case "disable":
		entry.Action = "user.disable"
		if u.IsAdmin && !u.Disabled {
			n, err := users.CountEnabledAdmins(ctx, tx)
			if err != nil {
				return entry, err
			}
			if n <= 1 {
				return entry, errors.New("cannot disable the last enabled administrator")
			}
		}
		if err := users.SetDisabled(ctx, tx, u.ID, true); err != nil {
			return entry, err
		}
	}
	n, err := auth.RevokeUserSessions(ctx, tx, u.ID)
	entry.Meta = sessionsRevoked{n}
	return entry, err
}

func (c command) newPassword(stdin bool) (string, error) {
	if stdin {
		scanner := bufio.NewScanner(c.input)
		scanner.Buffer(make([]byte, 1024), 4096)
		if !scanner.Scan() {
			return "", errors.New("could not read password from stdin")
		}
		password := scanner.Text()
		if e := httpx.PasswordError(password); e != nil {
			return "", errors.New(e.Message)
		}
		return password, nil
	}
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var raw [20]byte
	rand.Read(raw[:])
	var password strings.Builder
	for _, b := range raw {
		password.WriteByte(alphabet[b&31])
	}
	return password.String(), nil
}
