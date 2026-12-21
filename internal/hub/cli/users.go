package cli

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func (c command) user(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "create-admin" {
		return c.createAdmin(ctx, args[1:])
	}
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
	case "reset-password", "make-admin", "disable", "reset-2fa":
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
	unchanged := false
	err := d.Write(ctx, func(tx *db.Tx) error {
		u, err := users.ByEmail(ctx, tx, email)
		if errors.Is(err, db.ErrNotFound) {
			return errors.New("user not found")
		}
		if err != nil {
			return err
		}
		if verb == "disable" && u.Disabled {
			// A repeat has the effect of the first disable: no audit, no second ownership notice (S6-ADM-5).
			unchanged = true
			return nil
		}
		if verb == "reset-2fa" {
			var err error
			unchanged, err = resetTOTP(ctx, tx, u)
			return err
		}
		var members *workspaces.Service
		if verb == "disable" {
			if members, err = c.ownerNotices(ctx, d, tx); err != nil {
				return err
			}
		}
		entry, err := changeUser(ctx, tx, u, verb, hash, members)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, entry)
	})
	if err != nil {
		return err
	}
	switch {
	case unchanged && verb == "reset-2fa":
		_, err = fmt.Fprintln(c.output, "Two-factor sign-in is already off")
	case unchanged:
		_, err = fmt.Fprintln(c.output, "User already disabled")
	case verb == "reset-2fa":
		_, err = fmt.Fprintln(c.output, "Two-factor sign-in turned off; the user signs in with the password and can turn it on again")
	case verb == "reset-password" && !stdin:
		_, err = fmt.Fprintln(c.output, password)
	default:
		_, err = fmt.Fprintln(c.output, "User updated")
	}
	return err
}

// ownerNotices registers the hook the hub registers for ownership changes, so a disable from the CLI raises the
// same workspace_owner_changed incident and outbox rows as the API (S6-ADM-5). A running hub's sender picks them
// up on its next poll, a stopped one when it starts.
func (c command) ownerNotices(ctx context.Context, d *db.DB, tx *db.Tx) (*workspaces.Service, error) {
	stored, err := settings.Get(ctx, tx)
	if err != nil {
		return nil, err
	}
	cfg := c.cfg
	if err := cfg.ApplySettings(stored.PublicURL, stored.MachineURL); err != nil {
		return nil, err
	}
	members := workspaces.NewService()
	engine := alerting.New(d, c.clock, c.log, func() string { return cfg.PublicURL })
	return members, members.OnMemberChange(engine.OwnerChanged)
}

type sessionsRevoked struct {
	Count int64 `json:"sessions_revoked"`
}

func changeUser(ctx context.Context, tx *db.Tx, u users.User, verb, hash string, members *workspaces.Service) (access.Entry, error) {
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
		if err := members.RunOwnerDisabled(ctx, tx, u.ID, workspaces.ActorCLI); err != nil {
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

// createAdmin parses `user create-admin <email> --name <name> [--password-stdin]` (S0-SETUP-2).
func (c command) createAdmin(ctx context.Context, args []string) error {
	var email, name string
	var stdin, named bool
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--password-stdin" && !stdin:
			stdin = true
		case args[i] == "--name" && !named && i+1 < len(args):
			name, named = args[i+1], true
			i++
		case !strings.HasPrefix(args[i], "-") && email == "":
			email = args[i]
		default:
			return errUsage
		}
	}
	if email == "" || !named {
		return errUsage
	}
	normalized, ok := auth.NormalizeEmail(email)
	if !ok {
		return errors.New("invalid email address")
	}
	if e := httpx.NameError(name); e != nil {
		return errors.New("name: " + e.Message)
	}
	return c.maintenance(false, func() error {
		return c.writer(ctx, func(d *db.DB) error {
			return c.insertAdmin(ctx, d, normalized, strings.TrimSpace(name), stdin)
		})
	})
}

func (c command) insertAdmin(ctx context.Context, d *db.DB, email, name string, stdin bool) error {
	password, err := c.newPassword(stdin)
	if err != nil {
		return err
	}
	service, err := auth.New(ctx, d, c.clock, c.log)
	if err != nil {
		return err
	}
	hash, err := service.HashPassword(ctx, password)
	if err != nil {
		return err
	}
	err = d.Write(ctx, func(tx *db.Tx) error {
		if _, err := users.ByEmail(ctx, tx, email); err == nil {
			return errors.New("user already exists")
		} else if !errors.Is(err, db.ErrNotFound) {
			return err
		}
		id := db.NewID(c.clock)
		if err := users.Create(ctx, tx, users.NewUser{
			ID: id, Email: email, PasswordHash: hash, Name: name, Lang: "en", TZ: "UTC", IsAdmin: true,
		}); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Actor: "cli", Action: "user.create_admin", TargetType: "user", TargetID: id, Meta: struct {
			Email string `json:"email"`
		}{email}})
	})
	if err != nil {
		return err
	}
	if stdin {
		_, err = fmt.Fprintln(c.output, "Admin created")
	} else {
		_, err = fmt.Fprintln(c.output, password)
	}
	return err
}

// resetTOTP turns off a user's two-factor sign-in, admins included, and ends every session (S18-RST-2); true when
// it was already off, which changes and audits nothing.
func resetTOTP(ctx context.Context, tx *db.Tx, u users.User) (bool, error) {
	changed, n, err := auth.ResetTOTP(ctx, tx, u.ID)
	if err != nil || !changed {
		return !changed, err
	}
	return false, access.Audit(ctx, tx, access.Entry{Actor: "cli", Action: "user.reset_2fa", TargetType: "user", TargetID: u.ID, Meta: sessionsRevoked{n}})
}
