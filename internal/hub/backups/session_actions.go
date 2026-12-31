package backups

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

type SessionReadToken struct {
	IssuedReadToken
	RepoURL string `json:"repo_url"`
}

func (s *Service) IssueSessionReadToken(ctx context.Context, tx *db.Tx, workspace, id string, asOf *int64, trashDays int) (SessionReadToken, error) {
	record, err := visibleRepo(ctx, tx, workspace, id)
	if err != nil {
		return SessionReadToken{}, err
	}
	repo := record.repo
	user, _ := access.UserFrom(ctx)
	now := tx.Now().UTC()
	if asOf != nil && (*asOf > now.UnixMilli() || *asOf < now.AddDate(0, 0, -trashDays).UnixMilli()) {
		return SessionReadToken{}, ErrBadBackup
	}
	url := s.repoURL(repo.server)
	if url == nil {
		return SessionReadToken{}, ErrInvalidState
	}
	token, err := mintReadToken(ctx, tx, s.clock, id, &user.ID, asOf)
	if err != nil {
		return SessionReadToken{}, err
	}
	if err := access.Audit(ctx, tx, access.Entry{
		Action: "backup_repo.read_token", WorkspaceID: &workspace, TargetType: "backup_repo", TargetID: id,
		Meta: struct {
			RepoID     string `json:"repo_id"`
			ServerName string `json:"server_name"`
			ExpiresMS  int64  `json:"expires_ms"`
			AsOfMS     *int64 `json:"as_of_ms"`
		}{id, repo.name, token.ExpiresMS, asOf},
	}); err != nil {
		return SessionReadToken{}, err
	}
	reason := fmt.Sprintf("%s can read the backups of %s until %s, and up to %s while the access is in use",
		user.Name, repo.name, utcTokenTime(token.ExpiresMS), utcTokenTime(now.Add(readTokenLongest).UnixMilli()))
	if asOf != nil {
		reason += " as they were at " + utcTokenTime(*asOf)
	}
	event := repoAlert(repo, "backup_read_access", reason, now)
	event.Severity = alerting.Info
	if err := s.policy.alerts.Notify(ctx, tx, event); err != nil {
		return SessionReadToken{}, err
	}
	return SessionReadToken{IssuedReadToken: token, RepoURL: *url}, nil
}

func utcTokenTime(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func (s *Service) AllowLargeCleanup(ctx context.Context, tx *db.Tx, workspace, id string) (RepoView, error) {
	record, err := visibleRepo(ctx, tx, workspace, id)
	if err != nil {
		return RepoView{}, err
	}
	view, err := s.repoView(ctx, tx, workspace, id)
	if err != nil {
		return RepoView{}, err
	}
	if view.ArchivedMS != nil {
		return RepoView{}, ErrInvalidState
	}
	changed, err := allowLargeCleanup(ctx, tx, id)
	if err != nil || !changed {
		return view, err
	}
	view.LargeCleanupAllowed = true
	if err := access.Audit(ctx, tx, access.Entry{
		Action: "backup_repo.allow_large_cleanup", WorkspaceID: &workspace, TargetType: "backup_repo", TargetID: id,
		Meta: struct {
			ServerName string `json:"server_name"`
		}{view.ServerName},
	}); err != nil {
		return RepoView{}, err
	}
	user, _ := access.UserFrom(ctx)
	repo := record.repo
	repo.name = view.ServerName
	reason := fmt.Sprintf("%s allowed one cleanup of more than half of the backups of %s", user.Name, repo.name)
	event := repoAlert(repo, "backup_large_cleanup_allowed", reason, tx.Now())
	event.Severity = alerting.Info
	return view, s.policy.alerts.Notify(ctx, tx, event)
}

func (s *Service) RunNowAudited(ctx context.Context, tx *db.Tx, workspace, job string, request *string) (string, error) {
	run, reused, err := s.RunNowTx(ctx, tx, workspace, job, request)
	if err != nil || reused {
		return run.ID, err
	}
	return run.ID, access.Audit(ctx, tx, access.Entry{
		Action: "backup_job.run", WorkspaceID: &workspace, TargetType: "backup_job", TargetID: job,
		Meta: struct {
			RunID string `json:"run_id"`
		}{run.ID},
	})
}

func (s *Service) MaintainNowAudited(ctx context.Context, tx *db.Tx, workspace, id string, request *string) (string, error) {
	repo, reused, err := s.MaintainNowTx(ctx, tx, workspace, id, request)
	if err != nil {
		return "", err
	}
	if repo.MaintCommandID == nil {
		return "", errors.New("backup repository has no maintenance command")
	}
	command := *repo.MaintCommandID
	if reused {
		return command, nil
	}
	return command, access.Audit(ctx, tx, access.Entry{
		Action: "backup_repo.maintain", WorkspaceID: &workspace, TargetType: "backup_repo", TargetID: id,
		Meta: struct {
			CommandID string `json:"command_id"`
		}{command},
	})
}
