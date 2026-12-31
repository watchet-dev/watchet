package hostmetrics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type Network interface {
	Online() bool
	OnlineFor() time.Duration
}

func (s *Service) RegisterStatus(sv *servers.Service, ws *workspaces.Service, network Network) error {
	s.network = network
	return errors.Join(sv.RegisterTokenHook(s.rotateToken), ws.OnStatusChange(s.workspaceStatus))
}

// offlineAfter is the liveness deadline in seconds: the agent sends no more often than it samples.
func offlineAfter(send, sample int) int { return max(90, 3*max(send, sample)) }

const (
	statusTick = 10 * time.Second
	// maxStatusGap is the longest time between two checks. More of it means that the hub stood still or that its clock
	// was set, not that the servers were silent.
	maxStatusGap = statusTick + 30*time.Second
)

func (s *Service) statusLoop(ctx context.Context, ticker clock.Ticker) {
	defer close(s.statusDone)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
			if err := s.checkStatus(ctx); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "metrics offline check failed", "error", err)
			}
		}
	}
}

// checkStatus runs once per tick. After a pause of the hub, or a step of its clock, the servers get the same time to
// report as after its start.
func (s *Service) checkStatus(ctx context.Context) error {
	now := s.clock.Now()
	if gap, jumped := timeJump(s.lastCheck, now); jumped {
		s.started = now
		slog.WarnContext(ctx, "the hub stood still or its clock was set, offline checks wait", "gap", gap)
	}
	s.lastCheck = now
	return s.checkOffline(ctx)
}

// timeJump compares wall times: the monotonic clock of the process stands still while its host sleeps.
func timeJump(last, now time.Time) (time.Duration, bool) {
	gap := now.Round(0).Sub(last.Round(0))
	return gap, gap < 0 || gap > maxStatusGap
}

func (s *Service) offlineHold(now time.Time) bool {
	return now.Sub(s.started) < 90*time.Second || s.network == nil || !s.network.Online() || s.network.OnlineFor() < 2*time.Minute
}

func (s *Service) checkOffline(ctx context.Context) error {
	now := s.clock.Now()
	if s.offlineHold(now) {
		return nil
	}
	candidates, err := offlineCandidates(ctx, s.db.Reader(), now.UnixMilli())
	if err != nil || len(candidates) == 0 {
		return err
	}
	return s.db.Write(db.WithOp(ctx, "metrics_offline"), func(tx *db.Tx) error {
		// The network may have dropped, or the hub stood still, while this write waited in the queue (S3-ST-3).
		if _, jumped := timeJump(now, tx.Now()); jumped || s.offlineHold(tx.Now()) {
			return nil
		}
		for _, scope := range candidates {
			if err := s.maybeOffline(ctx, tx, scope); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) maybeOffline(ctx context.Context, tx *db.Tx, scope serverScope) error {
	now := tx.Now().UnixMilli()
	row, err := readServer(ctx, tx, scope)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.status == "online" && row.lastSampleMS != nil && *row.lastSampleMS > now {
		// A stamp from before the clock stepped back would hide a silent server until that time comes again.
		row.lastSampleMS = &now
		return setServerStatus(ctx, tx, scope, row)
	}
	deadline := int64(offlineAfter(row.sendInterval, row.sampleInterval)) * 1000
	if row.status != "online" || row.lastSampleMS == nil ||
		now-*row.lastSampleMS <= deadline || now-s.started.UnixMilli() <= deadline ||
		row.graceUntilMS != nil && *row.graceUntilMS > now {
		return nil
	}
	ws, err := workspaces.ByID(ctx, tx, scope.workspace)
	if err != nil || ws.Status != workspaces.Active {
		return err
	}
	gap := (now - *row.lastSampleMS) / 1000
	event, err := serverEvent(ctx, tx, scope, "server_offline", alerting.Critical, fmt.Sprintf("no data for %d s", gap))
	if err != nil {
		return err
	}
	event.Value = float64(gap)
	if err := s.alerts.Open(ctx, tx, event); err != nil {
		return err
	}
	row.status, row.statusSinceMS = "offline", &now
	return setServerStatus(ctx, tx, scope, row)
}

func (s *Service) rotateToken(ctx context.Context, tx *db.Tx, id string) error {
	scope, err := findServerScope(ctx, tx, id)
	if err != nil {
		return err
	}
	row, err := readServer(ctx, tx, scope)
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	row.status, row.statusSinceMS, row.lastSampleMS = "pending", &now, nil
	if err := setServerStatus(ctx, tx, scope, row); err != nil {
		return err
	}
	event, err := serverEvent(ctx, tx, scope, "server_offline", alerting.Critical, "token rotated")
	if err != nil {
		return err
	}
	if err := s.alerts.Resolve(ctx, tx, event); err != nil {
		return err
	}
	s.removeStateAfterCommit(tx, id)
	return nil
}

func (s *Service) workspaceStatus(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, _, to workspaces.Status) error {
	if to != workspaces.Active {
		return nil
	}
	return setWorkspaceGrace(ctx, tx, ws.ID, tx.Now().Add(11*time.Minute).UnixMilli())
}

func serverEvent(ctx context.Context, tx *db.Tx, scope serverScope, kind string, severity alerting.Severity, reason string) (alerting.Event, error) {
	name, slug, err := readServerIdentity(ctx, tx, scope)
	if err != nil {
		return alerting.Event{}, err
	}
	return alerting.Event{
		WorkspaceID: scope.workspace, SourceType: "server", SourceID: scope.id, SourceName: name,
		Kind: kind, Severity: severity, Reason: reason, URL: "/w/" + slug + "/servers/" + scope.id, At: tx.Now(),
	}, nil
}
