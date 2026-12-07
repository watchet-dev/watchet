package backups

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

// RegisterRepositoryLifecycle archives repositories before servers and workspaces are purged.
func (s *Storage) RegisterRepositoryLifecycle(servers *servers.Service, tasks *maintenance.Service) error {
	if err := servers.RegisterPurge("backups", s.archiveServer); err != nil {
		return err
	}
	return tasks.RegisterPurge("backups", s.PurgeWorkspace)
}

func (s *Storage) archiveServer(ctx context.Context, tx *db.Tx, serverID string) error {
	repo, err := archiveRepository(ctx, tx, serverID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if s.policy == nil {
		return nil
	}
	jobIDs, err := serverBackupJobs(ctx, tx, serverID)
	if err != nil {
		return err
	}
	for _, job := range jobIDs {
		if err := s.policy.alerts.ResolveAll(ctx, tx, "backup_job", job, "server deleted"); err != nil {
			return err
		}
	}
	if err := s.policy.alerts.ResolveAll(ctx, tx, "backup_repo", repo, "server deleted"); err != nil {
		return err
	}
	stamp := tx.Now().UnixMilli()
	tx.AfterCommit(func() {
		s.policy.mu.Lock()
		defer s.policy.mu.Unlock()
		if st := s.policy.repos[repo]; st != nil && st.window.command != "" {
			st.window.closeMS = &stamp
		}
	})
	return nil
}

func (s *Storage) PurgeWorkspace(ctx context.Context, workspace string) error {
	return s.db.WriteLow(ctx, func(tx *db.Tx) error {
		if err := purgeBackupWorkspace(ctx, tx, workspace); err != nil {
			return err
		}
		if s.policy != nil {
			tx.AfterCommit(func() {
				s.policy.mu.Lock()
				defer s.policy.mu.Unlock()
				for _, st := range s.policy.repos {
					if st.repo.workspace == workspace {
						st.repo.purged = true
					}
				}
			})
		}
		return nil
	})
}

type DumpRepository struct {
	ID, WorkspaceID, WorkspaceSlug, ServerID, ServerName string
	Archived                                             bool
	UsedBytes, TrashBytes                                int64
}

func (s *Storage) ListDumpRepositories(ctx context.Context) ([]DumpRepository, error) {
	return listDumpRepositories(ctx, s.db.Reader())
}

func (s *Storage) IssueCLIReadToken(ctx context.Context, repoID string) (IssuedReadToken, DumpRepository, error) {
	var token IssuedReadToken
	var repo DumpRepository
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		var err error
		repo, err = dumpRepository(ctx, tx, repoID)
		if err != nil {
			return err
		}
		token, err = mintReadToken(ctx, tx, s.clock, repo.ID, nil, nil)
		if err != nil {
			return err
		}
		return auditCLIRepo(ctx, tx, repo, "backup_repo.read_token", struct {
			RepoID     string `json:"repo_id"`
			ServerName string `json:"server_name"`
			ExpiresMS  int64  `json:"expires_ms"`
		}{repo.ID, repo.ServerName, token.ExpiresMS})
	})
	if err != nil {
		return IssuedReadToken{}, DumpRepository{}, err
	}
	return token, repo, nil
}

func (s *Storage) PurgeRepository(ctx context.Context, id string) error {
	repo, err := dumpRepository(ctx, s.db.Reader(), id)
	if err != nil {
		return err
	}
	if !repo.Archived {
		return errors.New("repository is not archived")
	}
	if !validRepositoryServer(repo.ServerID) {
		return errors.New("invalid repository location")
	}
	root, err := os.OpenRoot(filepath.Dir(s.root))
	if err != nil {
		return err
	}
	defer root.Close()
	for _, kind := range []string{"restic", "restic-trash"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := root.RemoveAll(filepath.Join(kind, repo.ServerID)); err != nil {
			return err
		}
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := deleteArchivedRepo(ctx, tx, id); err != nil {
			return err
		}
		return auditCLIRepo(ctx, tx, repo, "backup_repo.purge", struct {
			WorkspaceID string `json:"workspace_id"`
			ServerName  string `json:"server_name"`
			Bytes       int64  `json:"bytes"`
		}{repo.WorkspaceID, repo.ServerName, repo.UsedBytes + repo.TrashBytes})
	})
}

type TrashDay struct {
	Day   string
	Files int
	Bytes int64
}

func (s *Storage) ListTrash(ctx context.Context, server string) ([]TrashDay, error) {
	if !validRepositoryServer(server) {
		return nil, errors.New("invalid repository server")
	}
	root, err := os.OpenRoot(filepath.Dir(s.root))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var days []TrashDay
	dir := filepath.Join("restic-trash", server)
	err = scanDirectory(root, dir, func(entry os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() || !validTrashDay(entry.Name()) {
			return nil
		}
		day := TrashDay{Day: entry.Name()}
		err := walkTrashDay(root, filepath.Join(dir, day.Day), func(_, _ string, entry os.DirEntry) error {
			info, err := entry.Info()
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			day.Files++
			day.Bytes += info.Size()
			return nil
		})
		if err == nil {
			days = append(days, day)
		}
		return err
	})
	slices.SortFunc(days, func(a, b TrashDay) int {
		return strings.Compare(a.Day, b.Day)
	})
	return days, err
}

type TrashRestore struct {
	Moved   int `json:"moved"`
	Skipped int `json:"skipped"`
}

// AuditCLITrashList records a listing after the CLI has printed it successfully.
func (s *Storage) AuditCLITrashList(ctx context.Context, server string, days int) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		meta := struct {
			ServerID string `json:"server_id"`
			Days     int    `json:"days"`
		}{server, days}
		repo, err := dumpRepoForServer(ctx, tx, server)
		if errors.Is(err, db.ErrNotFound) {
			return access.Audit(ctx, tx, access.Entry{Actor: "cli", Action: "backup_repo.trash_list", TargetType: "backup_repo", Meta: meta})
		}
		if err != nil {
			return err
		}
		return auditCLIRepo(ctx, tx, repo, "backup_repo.trash_list", meta)
	})
}

func (s *Storage) RestoreTrash(ctx context.Context, server, since string) (TrashRestore, error) {
	var result TrashRestore
	if !validRepositoryServer(server) {
		return result, errors.New("invalid repository server")
	}
	if since != "" && !validTrashDay(since) {
		return result, errors.New("invalid trash date")
	}
	repo, err := dumpRepoForServer(ctx, s.db.Reader(), server)
	if err != nil {
		return result, err
	}
	root, err := os.OpenRoot(filepath.Dir(s.root))
	if err != nil {
		return result, err
	}
	defer root.Close()
	dir := filepath.Join("restic-trash", server)
	err = scanDirectory(root, dir, func(entry os.DirEntry) error {
		if !entry.IsDir() || !validTrashDay(entry.Name()) || entry.Name() < since {
			return nil
		}
		return walkTrashDay(root, filepath.Join(dir, entry.Name()), func(kind, src string, entry os.DirEntry) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := entry.Name()
			dst := filepath.Join("restic", server, kind, name)
			if kind == "data" {
				dst = filepath.Join("restic", server, kind, name[:2], name)
			}
			if err := root.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return err
			}
			if err := root.Link(src, dst); errors.Is(err, os.ErrExist) {
				result.Skipped++
				return nil
			} else if err != nil {
				return err
			}
			if err := root.Remove(src); err != nil {
				return err
			}
			result.Moved++
			return nil
		})
	})
	if err != nil {
		return result, err
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		return auditCLIRepo(ctx, tx, repo, "backup_repo.trash_restore", struct {
			ServerName string `json:"server_name"`
			TrashRestore
		}{repo.ServerName, result})
	})
	return result, err
}

func walkTrashDay(root *os.Root, dir string, visit func(kind, path string, entry os.DirEntry) error) error {
	for _, kind := range []string{"data", "index", "snapshots"} {
		from := filepath.Join(dir, kind)
		if err := scanDirectory(root, from, func(entry os.DirEntry) error {
			if !entry.Type().IsRegular() || !hexName(entry.Name(), 64) {
				return nil
			}
			return visit(kind, filepath.Join(from, entry.Name()), entry)
		}); err != nil {
			return err
		}
	}
	return nil
}

func auditCLIRepo(ctx context.Context, tx *db.Tx, repo DumpRepository, action string, meta any) error {
	return access.Audit(ctx, tx, access.Entry{
		Actor: "cli", Action: action, TargetType: "backup_repo", TargetID: repo.ID,
		WorkspaceID: &repo.WorkspaceID, Meta: meta,
	})
}
