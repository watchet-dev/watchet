package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/egress"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/s3"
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
			if err := c.useHubBucket(ctx, s, args); err != nil {
				return err
			}
			if args[0] == "repo" {
				return c.dumpRepo(ctx, d, s, args[1:])
			}
			if err := c.useServers(ctx, d, s); err != nil {
				return err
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
			if _, err := fmt.Fprintf(c.output, "%s\t%s\t%s\t%s\t%d\t%d\t%s\n",
				repo.ID, repo.WorkspaceSlug, repo.ServerName, state, repo.UsedBytes, repo.TrashBytes, repo.Place()); err != nil {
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

// useHubBucket gives the commands that read repositories the hub bucket of WATCHET_BACKUP_S3_* (S14-STO-9). A
// bucket that fails its check is reported; repositories on the disk stay usable.
func (c command) useHubBucket(ctx context.Context, s *backups.Storage, args []string) error {
	b := c.cfg.BackupS3
	if b == nil || args[0] == "repo" && (len(args) < 2 || args[1] != "purge") {
		return nil
	}
	s.UseHubBucket(backups.HubBucket{
		S3: s3.Config{
			Endpoint: b.Endpoint, Region: b.Region, Bucket: b.Bucket, AccessKeyID: b.AccessKeyID,
			SecretAccessKey: b.SecretAccessKey, PathStyle: b.PathStyle,
		},
		Prefix: b.Prefix, HTTP: &http.Client{}, TrashDays: c.cfg.BackupTrashDays,
	})
	if err := s.CheckHubBucket(ctx); err != nil {
		_, werr := fmt.Fprintf(c.output, "warning: %v\n", err)
		return werr
	}
	return nil
}

// useServers lets the trash commands reach the trash on workspaces' SFTP servers (S19-STO-9), through the same egress
// rules as the hub.
func (c command) useServers(ctx context.Context, d *db.DB, s *backups.Storage) error {
	keys, err := c.keyring()
	if err != nil {
		// The trash on the hub's disk needs no key: only a repository on a server fails without it.
		_, werr := fmt.Fprintf(c.output, "warning: %v\n", err)
		return werr
	}
	origins, err := settings.Get(ctx, d.Reader())
	if err != nil {
		return err
	}
	cfg := c.cfg
	if err := cfg.ApplySettings(origins.PublicURL, origins.MachineURL); err != nil {
		return err
	}
	guard := egress.New(func(ctx context.Context, workspace string) (bool, error) {
		return quota.AllowPrivateTargets(ctx, d.Reader(), workspace)
	}, func() (string, string) { return cfg.PublicURL, cfg.MachineURL })
	s.UseTargets(keys, guard.Workspace)
	s.UseServers(guard.DialWorkspaceSession)
	if err := guard.RefreshAddresses(ctx); err != nil {
		_, werr := fmt.Fprintf(c.output, "warning: %v\n", err)
		return werr
	}
	return nil
}
