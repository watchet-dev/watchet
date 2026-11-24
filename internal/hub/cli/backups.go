package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
)

type exportOptions struct {
	path  string
	force bool
}

func parseExport(args []string) (o exportOptions, err error) {
	for i := 0; i < len(args); i++ {
		key, value, inline := strings.Cut(args[i], "=")
		switch key {
		case "--out":
			if o.path != "" {
				return o, errUsage
			}
			if !inline {
				if i+1 == len(args) {
					return o, errUsage
				}
				i++
				value = args[i]
			}
			if value == "" || strings.HasPrefix(value, "--") {
				return o, errUsage
			}
			o.path = value
		case "--force":
			if inline || o.force {
				return o, errUsage
			}
			o.force = true
		default:
			return o, errUsage
		}
	}
	if o.path == "" {
		return o, errUsage
	}
	return o, nil
}

func (c command) backup(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errUsage
		}
		return c.backupList()
	case "restore":
		if len(args) != 2 || strings.HasPrefix(args[1], "--") {
			return errUsage
		}
		keys, err := c.keyring()
		if err != nil {
			return err
		}
		a := app.NewForRestore(c.cfg, keys, c.clock, io.Discard)
		return selfbackup.Restore(ctx, c.cfg.DataDir, args[1], keys, a.RestoreHooks(), c.output)
	case "create":
		o, err := parseExport(args[1:])
		if err != nil {
			return err
		}
		return c.backupExport(ctx, "", o)
	case "download":
		if len(args) < 2 || !selfbackup.ValidName(args[1]) {
			return errUsage
		}
		o, err := parseExport(args[2:])
		if err != nil {
			return err
		}
		return c.backupExport(ctx, args[1], o)
	default:
		return errUsage
	}
}

func (c command) backupList() error {
	service := selfbackup.New(c.cfg.DataDir, nil, nil, c.clock, nil)
	rows, err := service.List()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(c.output, "%s\t%d\t%d\n", row.Name, row.Size, row.Created); err != nil {
			return err
		}
	}
	return nil
}

func (c command) backupExport(ctx context.Context, name string, o exportOptions) error {
	if !o.force {
		if _, err := os.Lstat(o.path); err == nil {
			return errors.New("output already exists; use --force")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return c.maintenance(false, func() error {
		return c.writer(ctx, func(d *db.DB) error {
			if name != "" {
				return c.backupDownload(ctx, d, name, o)
			}
			keys, err := c.keyring()
			if err != nil {
				return err
			}
			service := selfbackup.New(c.cfg.DataDir, d, keys, c.clock, nil)
			info, err := service.CreateExport(ctx, func(source *os.File) (func() error, func() error, error) {
				temp, err := stageExport(ctx, o, source)
				if err != nil {
					return nil, nil, err
				}
				return func() error { return publishExport(o, temp) }, func() error {
					err := os.Remove(temp)
					if errors.Is(err, os.ErrNotExist) {
						return nil
					}
					return err
				}, nil
			})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(c.output, info.Name)
			return err
		})
	})
}

func (c command) backupDownload(ctx context.Context, d *db.DB, name string, o exportOptions) (err error) {
	service := selfbackup.New(c.cfg.DataDir, nil, nil, c.clock, nil)
	from, err := service.Open(name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, from.Close()) }()
	temp, err := stageExport(ctx, o, from)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp) }()
	var publishErr error
	err = d.Write(ctx, func(tx *db.Tx) error {
		if err := access.Audit(ctx, tx, access.Entry{
			Actor: "cli", Action: "selfbackup.download", TargetType: "selfbackup", TargetID: name,
			Meta: struct {
				Name string `json:"name"`
			}{name},
		}); err != nil {
			return err
		}
		tx.AfterCommit(func() { publishErr = publishExport(o, temp) })
		return nil
	})
	if err := errors.Join(err, publishErr); err != nil {
		return err
	}
	_, err = fmt.Fprintln(c.output, name)
	return err
}

type exportReader struct {
	ctx  context.Context
	from io.Reader
}

func (r exportReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.from.Read(b)
}

func stageExport(ctx context.Context, o exportOptions, from io.Reader) (name string, err error) {
	temp, err := os.CreateTemp(filepath.Dir(o.path), ".watchet-export-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(temp.Name())
		}
	}()
	if _, err := io.Copy(temp, exportReader{ctx, from}); err != nil {
		return "", errors.Join(err, temp.Close())
	}
	return temp.Name(), errors.Join(temp.Sync(), temp.Close())
}

func publishExport(o exportOptions, temp string) (err error) {
	if o.force {
		err = os.Rename(temp, o.path)
	} else {
		err = os.Link(temp, o.path)
		if errors.Is(err, os.ErrExist) {
			return errors.New("output already exists; use --force")
		}
	}
	if err != nil {
		return err
	}
	target, err := os.Open(filepath.Dir(o.path))
	if err != nil {
		return err
	}
	return errors.Join(target.Sync(), target.Close())
}
