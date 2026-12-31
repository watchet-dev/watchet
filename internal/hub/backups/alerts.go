package backups

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

const repositoryMissingAlert = "backup_repository_missing"

type backupAlertSource struct {
	db  *db.DB
	job bool
}

func (backupAlertSource) Channels(context.Context, string) ([]string, error) { return nil, nil }

func (s backupAlertSource) MutedUntil(ctx context.Context, id string) (time.Time, error) {
	value, err := backupMutedUntil(ctx, s.db.Reader(), id, s.job)
	if value == nil || err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(*value), nil
}

// Covering names the server of a backup job or repository: a window of the server holds its backup alerts (S20-ALR-2).
func (s backupAlertSource) Covering(ctx context.Context, q db.Querier, workspace, id string) ([]windows.Object, error) {
	server, err := backupServer(ctx, q, workspace, id, s.job)
	if err != nil || server == "" {
		return nil, err
	}
	return []windows.Object{{Type: windows.Server, ID: server}}, nil
}

func (s backupAlertSource) Exists(ctx context.Context, q db.Querier, workspace, id string) (bool, error) {
	if s.job {
		return alertJobExists(ctx, q, workspace, id)
	}
	return alertRepoExists(ctx, q, workspace, id)
}

func registerBackupAlerts(e *alerting.Engine, d *db.DB) error {
	if err := e.RegisterSource("backup_job", backupAlertSource{db: d, job: true}); err != nil {
		return err
	}
	if err := e.RegisterSource("backup_repo", backupAlertSource{db: d}); err != nil {
		return err
	}
	for _, kind := range []alerting.KindSpec{
		{Name: "backup_failed", SourceType: "backup_job", Severity: alerting.Critical},
		{Name: "backup_missed", SourceType: "backup_job", Severity: alerting.Critical},
		{Name: "backup_check_failed", SourceType: "backup_repo", Severity: alerting.Critical},
		{Name: "backup_maintenance_failed", SourceType: "backup_repo", Severity: alerting.Warning},
		{Name: "backup_unexpected_delete", SourceType: "backup_repo", Severity: alerting.Critical, Point: true, Mandatory: true},
		{Name: repositoryMissingAlert, SourceType: "backup_repo", Severity: alerting.Critical},
		{Name: "backup_mass_delete", SourceType: "backup_repo", Severity: alerting.Critical, Point: true, Mandatory: true},
		{Name: "backup_large_cleanup_allowed", SourceType: "backup_repo", Severity: alerting.Info, Point: true, Mandatory: true},
		{Name: "backup_retention_lowered", SourceType: "backup_job", Severity: alerting.Info, Point: true, Mandatory: true},
		{Name: "backup_read_access", SourceType: "backup_repo", Severity: alerting.Info, Point: true, Mandatory: true},
		{Name: "backup_files_damaged", SourceType: "backup_repo", Severity: alerting.Critical, Point: true, Mandatory: true},
		{Name: "backup_source_removed", SourceType: "backup_job", Severity: alerting.Warning, Point: true},
		{Name: "backup_storage_low", SourceType: "hub", Severity: alerting.Critical, HubLevel: true},
		{Name: "backup_bucket_unversioned", SourceType: "hub", Severity: alerting.Critical, HubLevel: true},
		{Name: shrinkAlertKey, SourceType: "backup_job", Severity: alerting.Warning, Point: true},
		{Name: "backup_target_proposed", SourceType: "workspace", Severity: alerting.Info, Point: true, Mandatory: true},
		{Name: "backup_target_approved", SourceType: "workspace", Severity: alerting.Info, Point: true, Mandatory: true},
		{Name: "backup_target_cancelled", SourceType: "workspace", Severity: alerting.Info, Point: true, Mandatory: true},
		{Name: "backup_target_applied", SourceType: "workspace", Severity: alerting.Info, Point: true, Mandatory: true},
		{Name: targetLowAlert, SourceType: "workspace", Severity: alerting.Warning},
		{Name: "backup_target_key_replaced", SourceType: "workspace", Severity: alerting.Info, Point: true, Mandatory: true},
		{Name: targetFailedAlert, SourceType: "workspace", Severity: alerting.Warning, Point: true, Mandatory: true},
		{Name: "backup_target_review", SourceType: "hub", Severity: alerting.Info, Point: true, HubLevel: true},
	} {
		kind.DefaultOn = true
		if err := e.RegisterKind(kind); err != nil {
			return err
		}
	}
	return nil
}
