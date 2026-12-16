package backups

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

// maintenanceKinds are the repository alerts that only the next maintenance closes: weekly, and never for a server
// that is gone or offline, hence the manual close (S5-API-12).
var maintenanceKinds = map[string]alerting.Severity{
	"backup_check_failed":       alerting.Critical,
	"backup_maintenance_failed": alerting.Warning,
}

// completeRepoViews adds what the repository rows do not hold: whether the maintenance command still runs, the
// failed last maintenance's error and log tail, and whether its alerts are open (S5-MAI-6).
func (s *Service) completeRepoViews(ctx context.Context, q db.Querier, workspace string, views []RepoView) error {
	if err := s.setActiveMaintenance(ctx, q, workspace, views); err != nil {
		return err
	}
	for i := range views {
		if err := s.setMaintenanceFailure(ctx, q, workspace, &views[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) setMaintenanceFailure(ctx context.Context, q db.Querier, workspace string, view *RepoView) error {
	open, err := openMaintenanceAlerts(ctx, q, workspace, view.ID)
	if err != nil {
		return err
	}
	view.MaintenanceAlertsOpen = len(open) > 0
	if view.LastMaintenanceOK == nil || *view.LastMaintenanceOK || view.maintenanceID == nil || view.MaintenanceActive {
		return nil
	}
	command, err := s.gateway.GetCommand(ctx, q, workspace, view.ServerID, *view.maintenanceID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	body, _ := readMaintenance(command.State, command.Result, command.Error)
	view.LastMaintenanceError, view.LastMaintenanceLog = body.Error, body.LogTail
	return nil
}

func openMaintenanceAlerts(ctx context.Context, q db.Querier, workspace, repo string) ([]string, error) {
	details, err := alerting.OpenDetails(ctx, q, workspace, "backup_repo", repo)
	if err != nil {
		return nil, err
	}
	var kinds []string
	for _, detail := range details {
		if _, ok := maintenanceKinds[detail.Kind]; ok && !slices.Contains(kinds, detail.Kind) {
			kinds = append(kinds, detail.Kind)
		}
	}
	slices.Sort(kinds)
	return kinds, nil
}

// ResolveMaintenanceAlerts closes the repository's open maintenance and check alerts by hand (S5-API-12). With none
// open it writes nothing, so a retried request is harmless.
func (s *Service) ResolveMaintenanceAlerts(ctx context.Context, tx *db.Tx, workspace, id string) (RepoView, error) {
	record, err := visibleRepo(ctx, tx, workspace, id)
	if err != nil {
		return RepoView{}, err
	}
	open, err := openMaintenanceAlerts(ctx, tx, workspace, id)
	if err != nil {
		return RepoView{}, err
	}
	view, err := s.repoView(ctx, tx, workspace, id)
	if err != nil || len(open) == 0 {
		return view, err
	}
	user, _ := access.UserFrom(ctx)
	repo := record.repo
	repo.name = view.ServerName
	for _, kind := range open {
		event := repoAlert(repo, kind, fmt.Sprintf("Alert closed by hand by %s", user.Name), tx.Now())
		event.Severity = maintenanceKinds[kind]
		if err := s.policy.alerts.Resolve(ctx, tx, event); err != nil {
			return RepoView{}, err
		}
	}
	if err := access.Audit(ctx, tx, access.Entry{
		Action: "backup_repo.resolve_alerts", WorkspaceID: &workspace, TargetType: "backup_repo", TargetID: id,
		Meta: struct {
			ServerName string   `json:"server_name"`
			Kinds      []string `json:"kinds"`
		}{view.ServerName, open},
	}); err != nil {
		return RepoView{}, err
	}
	return s.repoView(ctx, tx, workspace, id)
}
