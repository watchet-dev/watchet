package backups

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

// restoreChanges keeps the delayed changes of a restored database from taking effect: they may have been cancelled
// after the backup, and their waiting time is long over. An approved storage change needs a new approval, and a
// waiting reduction of retention is dropped, so that it deletes no dump (S5-HK-4).
func (*storagePolicy) restoreChanges(ctx context.Context, tx *db.Tx, report io.Writer) error {
	held := func(table string, hold func(context.Context, *db.Tx) (int64, error), one, many string) error {
		exists, err := db.HasTable(ctx, tx, table)
		if err != nil || !exists {
			return err
		}
		n, err := hold(ctx, tx)
		if err != nil {
			return err
		}
		if n == 1 {
			many = one
		}
		_, err = fmt.Fprintf(report, "%d %s\n", n, many)
		return err
	}
	if err := held("backup_targets", withdrawApprovals, "approved backup storage change needs a new approval",
		"approved backup storage changes need a new approval"); err != nil {
		return err
	}
	return held("backup_jobs", dropPendingRetention, "waiting retention reduction dropped", "waiting retention reductions dropped")
}

// tokenRotated tells the workspace that a new agent token was issued for a server with backups: whoever takes it can
// read them, as with a read token (S5-ALR-5).
func (s *Storage) tokenRotated(ctx context.Context, tx *db.Tx, server string) error {
	if s.policy == nil {
		return nil
	}
	workspace, err := servers.Scope(ctx, tx, server)
	if err != nil {
		return err
	}
	repo, err := repoForAgent(ctx, tx, workspace, server)
	if errors.Is(err, db.ErrNotFound) || err == nil && repo.initializedMS == nil {
		return nil
	}
	if err != nil {
		return err
	}
	user, _ := access.UserFrom(ctx)
	event := repoAlert(repo.policyRepo, "backup_read_access",
		fmt.Sprintf("%s issued a new agent token for %s: the agent that takes it can read its backups", user.Name, repo.name), tx.Now())
	event.Severity = alerting.Info
	return s.policy.alerts.Notify(ctx, tx, event)
}
