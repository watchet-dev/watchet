package sites

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

type storedPlan struct {
	key   schedule.Key
	scope checkScope
	first time.Time
}

func loadPlans(ctx context.Context, q db.Querier) ([]storedPlan, error) {
	type workspaceInfo struct {
		id     string
		active bool
	}
	workspaces, err := collect(ctx, q, "SELECT id,status='active' FROM workspaces WHERE purged_ms IS NULL",
		func(row scanner) (ws workspaceInfo, err error) {
			err = row.Scan(&ws.id, &ws.active)
			return ws, err
		})
	if err != nil {
		return nil, err
	}
	var plans []storedPlan
	for _, ws := range workspaces {
		sites, err := workspaceSitePlans(ctx, q, ws.id, ws.active)
		if err != nil {
			return nil, err
		}
		targets, err := workspaceTLSScopes(ctx, q, ws.id)
		if err != nil {
			return nil, err
		}
		plans = append(plans, sites...)
		plans = append(plans, targets...)
	}
	return plans, nil
}

func workspaceSitePlans(ctx context.Context, q db.Querier, ws string, active bool) ([]storedPlan, error) {
	return collect(ctx, q, `SELECT s.id,s.config_rev,s.interval_s,s.paused,st.last_counted_ms
 FROM sites s JOIN site_state st ON st.site_id=s.id WHERE s.workspace_id=? ORDER BY s.id`,
		func(row scanner) (p storedPlan, err error) {
			var id string
			var interval int
			var paused bool
			var last *int64
			err = row.Scan(&id, &p.scope.rev, &interval, &paused, &last)
			p.key, p.scope.workspace = schedule.Key("site:"+id), ws
			if active && !paused {
				p.scope.interval = time.Duration(interval) * time.Second
				if last != nil {
					p.first = time.UnixMilli(*last).Add(p.scope.interval)
				}
			}
			return p, err
		}, ws)
}

func workspaceTLSScopes(ctx context.Context, q db.Querier, ws string) ([]storedPlan, error) {
	return collect(ctx, q, "SELECT id,rev FROM ssl_targets WHERE workspace_id=? ORDER BY id",
		func(row scanner) (p storedPlan, err error) {
			var id string
			err = row.Scan(&id, &p.scope.rev)
			p.key, p.scope.workspace = schedule.Key("ssl:"+id), ws
			return p, err
		}, ws)
}
