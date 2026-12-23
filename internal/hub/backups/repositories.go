package backups

import (
	"context"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

// RegisterRepositoryLifecycle archives repositories before servers and workspaces are purged, and reports new agent
// tokens of servers with backups.
func (s *Storage) RegisterRepositoryLifecycle(servers *servers.Service, tasks *maintenance.Service) error {
	if err := servers.RegisterPurge("backups", s.archiveServer); err != nil {
		return err
	}
	if err := servers.RegisterTokenHook(s.tokenRotated); err != nil {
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
		if err := forgetTargetSecrets(ctx, tx, workspace); err != nil {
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
	place                                                repoPlace
}

// Place is where the repository is: disk, hub-bucket, or a workspace's own bucket or sftp (S14-STO-9, S19-STO-9).
func (r DumpRepository) Place() string {
	switch {
	case r.place.sftp:
		return "sftp"
	case r.place.ownBucket():
		return "bucket"
	case r.place.storage == "bucket":
		return "hub-bucket"
	case r.place.moving:
		return "disk (moving)"
	}
	return "disk"
}

func (r DumpRepository) policyRepo() policyRepo {
	return policyRepo{id: r.ID, workspace: r.WorkspaceID, server: r.ServerID, name: r.ServerName, slug: r.WorkspaceSlug, place: r.place}
}

func (s *Storage) ListDumpRepositories(ctx context.Context) ([]DumpRepository, error) {
	return listDumpRepositories(ctx, s.db.Reader())
}

// IssueCLIReadToken issues a read token for a repository named by its id or its server's id.
func (s *Storage) IssueCLIReadToken(ctx context.Context, ref string) (IssuedReadToken, DumpRepository, error) {
	var token IssuedReadToken
	var repo DumpRepository
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		var err error
		repo, err = dumpRepository(ctx, tx, ref)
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

// PurgeRepository deletes an archived repository's files and its rows. A repository in a workspace's own bucket
// loses only the hub's records: the bucket is the client's (S14-STO-9).
func (s *Storage) PurgeRepository(ctx context.Context, ref string) error {
	repo, err := dumpRepository(ctx, s.db.Reader(), ref)
	if err != nil {
		return err
	}
	if !repo.Archived {
		return errors.New("repository is not archived")
	}
	if !validRepositoryServer(repo.ServerID) {
		return errors.New("invalid repository location")
	}
	if !repo.place.ownBucket() {
		objects, err := s.objects(ctx, repo.policyRepo())
		if err != nil {
			return err
		}
		if err := s.db.Write(ctx, func(tx *db.Tx) error { return startPurge(ctx, tx, repo.ID) }); err != nil {
			return err
		}
		if err := objects.purge(ctx); err != nil {
			return err
		}
	}
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if err := deleteArchivedRepo(ctx, tx, repo.ID); err != nil {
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

var errOwnBucketTrash = errors.New("the repository is in its workspace's own bucket: its trash is that bucket's own versions")

// trashObjects resolves the repository a trash command names; the versions in a workspace's own bucket are not the
// hub's to edit, while the trash on its SFTP server is the hub's own work (S19-STO-9).
func (s *Storage) trashObjects(ctx context.Context, ref string) (DumpRepository, repoObjects, error) {
	repo, err := dumpRepository(ctx, s.db.Reader(), ref)
	if err != nil {
		return repo, nil, err
	}
	if !validRepositoryServer(repo.ServerID) {
		return repo, nil, errors.New("invalid repository server")
	}
	if repo.place.ownBucket() && !repo.place.sftp {
		return repo, nil, errOwnBucketTrash
	}
	objects, err := s.objects(ctx, repo.policyRepo())
	return repo, objects, err
}

// ListTrash counts a repository's trash by day; ref is a repository id or its server's id.
func (s *Storage) ListTrash(ctx context.Context, ref string) ([]TrashDay, error) {
	_, objects, err := s.trashObjects(ctx, ref)
	if errors.Is(err, db.ErrNotFound) && validRepositoryServer(ref) {
		return diskObjects{base: s.base, server: ref}.trashDays(ctx)
	}
	if err != nil {
		return nil, err
	}
	return objects.trashDays(ctx)
}

type TrashRestore struct {
	Moved   int `json:"moved"`
	Skipped int `json:"skipped"`
}

// AuditCLITrashList records a listing after the CLI has printed it successfully.
func (s *Storage) AuditCLITrashList(ctx context.Context, ref string, days int) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		meta := struct {
			ServerID string `json:"server_id"`
			Days     int    `json:"days"`
		}{ref, days}
		repo, err := dumpRepository(ctx, tx, ref)
		if errors.Is(err, db.ErrNotFound) {
			return access.Audit(ctx, tx, access.Entry{Actor: "cli", Action: "backup_repo.trash_list", TargetType: "backup_repo", Meta: meta})
		}
		if err != nil {
			return err
		}
		meta.ServerID = repo.ServerID
		return auditCLIRepo(ctx, tx, repo, "backup_repo.trash_list", meta)
	})
}

// RestoreTrash moves trash files from since on back into the repository; ref is a repository id or its server's id.
func (s *Storage) RestoreTrash(ctx context.Context, ref, since string) (TrashRestore, error) {
	var result TrashRestore
	if since != "" && !validTrashDay(since) {
		return result, errors.New("invalid trash date")
	}
	repo, objects, err := s.trashObjects(ctx, ref)
	if err != nil {
		return result, err
	}
	result, err = objects.restoreTrash(ctx, since)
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

func auditCLIRepo(ctx context.Context, tx *db.Tx, repo DumpRepository, action string, meta any) error {
	return access.Audit(ctx, tx, access.Entry{
		Actor: "cli", Action: action, TargetType: "backup_repo", TargetID: repo.ID,
		WorkspaceID: &repo.WorkspaceID, Meta: meta,
	})
}
