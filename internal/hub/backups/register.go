package backups

import (
	"io"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/dashboard"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/maintenance"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/selfbackup"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type Registration struct {
	Router      *httpx.Router
	Access      *access.Service
	Alerting    *alerting.Engine
	Jobs        *jobs.Runner
	Restore     *selfbackup.Service
	Servers     *servers.Service
	Maintenance *maintenance.Service
	Workspaces  *workspaces.Service
	Dashboard   *dashboard.Registry
	Quota       *quota.Service
	AddMetrics  func(func(io.Writer)) error
	Policy      PolicyConfig
	TrashDays   int
}

// Register installs the database backup service into the hub registries.
func (s *Service) Register(d Registration) error {
	for _, register := range []func() error{
		func() error { return s.Storage.Register(d.Router, d.Access) },
		func() error { return s.RegisterPolicy(d.Policy, d.Alerting, d.Jobs, d.Restore, nil) },
		func() error { return d.Quota.Register("backup_gb", 20) },
		func() error { return d.Quota.Count("backup_gb", s.quotaBytes) },
		func() error { return s.RegisterRepositoryLifecycle(d.Servers, d.Maintenance) },
		func() error { return s.RegisterScheduling(d.Jobs) },
		func() error { return d.Workspaces.OnStatusChange(s.workspaceChanged) },
		func() error { return s.RegisterHousekeeping(d.Maintenance, d.Jobs, d.TrashDays) },
		func() error { return s.RegisterBuckets(d.Jobs) },
		func() error { return d.Dashboard.Register("backups", s.Dashboard) },
		func() error { return d.AddMetrics(s.WriteMetrics) },
	} {
		if err := register(); err != nil {
			return err
		}
	}
	return nil
}
