package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

func (c command) dumps(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errUsage
	}
	if err := validateDumpArgs(args); err != nil {
		return err
	}
	return c.maintenance(false, func() error {
		return c.writer(ctx, func(d *db.DB) error {
			s := backups.NewStorage(c.cfg.DataDir, d, c.clock, nil)
			if args[0] == "repo" {
				return c.dumpRepo(ctx, d, s, args[1:])
			}
			return c.dumpTrash(ctx, s, args[1:])
		})
	})
}

func validateDumpArgs(args []string) error {
	switch args[0] + "/" + args[1] {
	case "repo/list":
		if len(args) == 2 {
			return nil
		}
	case "repo/read-token", "trash/list":
		if len(args) == 3 && !strings.HasPrefix(args[2], "--") {
			return nil
		}
	case "repo/purge":
		if len(args) == 4 && !strings.HasPrefix(args[2], "--") && args[3] == "--yes" {
			return nil
		}
	case "trash/restore":
		if len(args) >= 3 && !strings.HasPrefix(args[2], "--") {
			if len(args) == 3 {
				return nil
			}
			if len(args) == 5 && args[3] == "--since" {
				if _, err := time.Parse(time.DateOnly, args[4]); err == nil {
					return nil
				}
			}
		}
	}
	return errUsage
}

func (c command) dumpRepo(ctx context.Context, d *db.DB, s *backups.Storage, args []string) error {
	switch args[0] {
	case "list":
		repos, err := s.ListDumpRepositories(ctx)
		if err != nil {
			return err
		}
		for _, repo := range repos {
			state := "active"
			if repo.Archived {
				state = "archived"
			}
			if _, err := fmt.Fprintf(c.output, "%s\t%s\t%s\t%s\t%d\t%d\n",
				repo.ID, repo.WorkspaceSlug, repo.ServerName, state, repo.UsedBytes, repo.TrashBytes); err != nil {
				return err
			}
		}
		return d.Write(ctx, func(tx *db.Tx) error {
			return access.Audit(ctx, tx, access.Entry{
				Actor: "cli", Action: "backup_repo.list", TargetType: "backup_repo",
				Meta: struct {
					Count int `json:"count"`
				}{len(repos)},
			})
		})
	case "purge":
		return s.PurgeRepository(ctx, args[1])
	case "read-token":
		origins, err := settings.Get(ctx, d.Reader())
		if err != nil {
			return err
		}
		cfg := c.cfg
		if err := cfg.ApplySettings(origins.PublicURL, origins.MachineURL); err != nil {
			return err
		}
		if cfg.MachineURL == "" {
			return errors.New("machine URL is not configured")
		}
		token, repo, err := s.IssueCLIReadToken(ctx, args[1])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(c.output, "RESTIC_REPOSITORY=rest:%s/api/watchet/restic/%s/\nRESTIC_REST_USERNAME=%s\nRESTIC_REST_PASSWORD=%s\nExpires: %s\n",
			cfg.MachineURL, repo.ServerID, token.Username, token.Token, time.UnixMilli(token.ExpiresMS).UTC().Format(time.RFC3339))
		return err
	default:
		return errUsage
	}
}

func (c command) dumpTrash(ctx context.Context, s *backups.Storage, args []string) error {
	if args[0] == "list" {
		days, err := s.ListTrash(ctx, args[1])
		if err != nil {
			return err
		}
		for _, day := range days {
			if _, err := fmt.Fprintf(c.output, "%s\t%d\t%d\n", day.Day, day.Files, day.Bytes); err != nil {
				return err
			}
		}
		return s.AuditCLITrashList(ctx, args[1], len(days))
	}
	var since string
	if len(args) == 4 {
		since = args[3]
	}
	result, err := s.RestoreTrash(ctx, args[1], since)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.output, "Moved: %d\nSkipped: %d\nRun restic check on the repository.\n", result.Moved, result.Skipped)
	return err
}
