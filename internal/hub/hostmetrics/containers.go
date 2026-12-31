package hostmetrics

import (
	"context"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

// goneMemory is how long the hub remembers that a container ran after it is gone: one that comes back under its name and
// does not start, as after a failed update, counts as down (S3-CTR-7).
const goneMemory = 24 * time.Hour

type containerStreak struct {
	running int
	open    bool
}

func (s *Service) evaluateContainers(ctx context.Context, tx *db.Tx, scope serverScope, cfg serverConfig,
	e *evaluation, obs sample, receivedMS int64, rule alerting.RuleView,
) error {
	if !cfg.dockerEnabled {
		e.dockerLostMS = 0
		if err := s.resolveContainers(ctx, tx, scope, e, "docker monitoring off"); err != nil {
			return err
		}
		return deleteContainers(ctx, tx, scope)
	}
	if !rule.Enabled {
		if err := s.resolveContainers(ctx, tx, scope, e, "rule disabled"); err != nil {
			return err
		}
	}
	rows, err := readContainers(ctx, tx, scope)
	if err != nil {
		return err
	}
	if obs.docker.State == "unavailable" {
		// A slow Docker answer says nothing about the containers: running ones count as down only once Docker has
		// been unavailable for the rule's delay, from its first unavailable observation (S3-CTR-3).
		if e.dockerLostMS == 0 {
			e.dockerLostMS = receivedMS
		}
		lost := receivedMS-e.dockerLostMS >= int64(rule.DurationS)*1000
		for _, row := range rows {
			if !row.seenRunning || row.downSinceMS == nil && !lost {
				continue
			}
			if row.downSinceMS == nil {
				since := e.dockerLostMS
				row.downSinceMS = &since
			}
			if err := s.containerDown(ctx, tx, scope, e, &row, "docker unavailable", receivedMS, rule); err != nil {
				return err
			}
			if err := putContainer(ctx, tx, scope, row); err != nil {
				return err
			}
		}
		return nil
	}
	e.dockerLostMS = 0
	present := make(map[string]observedContainer, len(obs.containers))
	for _, obs := range obs.containers {
		present[obs.Name] = obs
	}
	known := make(map[string]containerRow, len(rows))
	for _, row := range rows {
		if _, listed := present[row.name]; listed || (obs.docker.Truncated || obs.docker.incomplete) && !slices.Contains(obs.docker.gone, row.name) {
			// The list may leave out a container that is down: its delay goes on (S3-CTR-2).
			if !listed && row.state == "running" && (row.downSinceMS != nil || e.containers[row.name].open) {
				// Down only because Docker did not answer, and now it does.
				if e.containers[row.name].open {
					if err := s.applyAlert(ctx, tx, scope, thresholdKey{"container_down", row.name}, resolveAction, "running", 0); err != nil {
						return err
					}
				}
				delete(e.containers, row.name)
				row.downSinceMS = nil
				if err := putContainer(ctx, tx, scope, row); err != nil {
					return err
				}
			} else if !listed && row.downSinceMS != nil {
				reason := row.state
				if reason == "missing" {
					reason = "removed"
				}
				if err := s.containerDown(ctx, tx, scope, e, &row, reason, receivedMS, rule); err != nil {
					return err
				}
			}
			known[row.name] = row
			continue
		}
		if cfg.dockerRemoved && row.seenRunning {
			row.state = "missing"
			if err := s.containerDown(ctx, tx, scope, e, &row, "removed", receivedMS, rule); err != nil {
				return err
			}
			if err := putContainer(ctx, tx, scope, row); err != nil {
				return err
			}
			known[row.name] = row
			continue
		}
		if e.containers[row.name].open {
			if err := s.applyAlert(ctx, tx, scope, thresholdKey{"container_down", row.name}, resolveAction, "removed", 0); err != nil {
				return err
			}
		}
		delete(e.containers, row.name)
		if err := forgetContainer(ctx, tx, scope, row, receivedMS); err != nil {
			return err
		}
	}
	for _, obs := range obs.containers {
		row, exists := known[obs.Name]
		if !exists && len(known) >= 100 {
			s.warnHourly("server "+scope.id, "server container tracking limit reached", tx.Now())
			continue
		}
		if !exists {
			if row.seenRunning, err = ranBefore(ctx, tx, scope, obs.Name, receivedMS); err != nil {
				return err
			}
			row.seenRunning = row.seenRunning || obs.Ran
		}
		row.name, row.image, row.state, row.updatedMS = obs.Name, obs.Image, obs.State, receivedMS
		switch row.state {
		case "running":
			row.seenRunning, row.downSinceMS = true, nil
			streak := e.containers[row.name]
			if streak.open {
				streak.running++
				if streak.running == 2 {
					if err := s.applyAlert(ctx, tx, scope, thresholdKey{"container_down", row.name}, resolveAction, "running", 0); err != nil {
						return err
					}
					streak = containerStreak{}
				}
			}
			e.containers[row.name] = streak
		case "paused":
		default:
			if err := s.containerDown(ctx, tx, scope, e, &row, row.state, receivedMS, rule); err != nil {
				return err
			}
		}
		if err := putContainer(ctx, tx, scope, row); err != nil {
			return err
		}
		known[row.name] = row
	}
	return nil
}

func (s *Service) containerDown(ctx context.Context, tx *db.Tx, scope serverScope, e *evaluation,
	row *containerRow, reason string, receivedMS int64, rule alerting.RuleView,
) error {
	streak := e.containers[row.name]
	streak.running = 0
	row.updatedMS = receivedMS
	if row.seenRunning && row.downSinceMS == nil {
		row.downSinceMS = &receivedMS
	}
	if rule.Enabled && !streak.open && row.downSinceMS != nil && receivedMS-*row.downSinceMS >= int64(rule.DurationS)*1000 {
		if err := s.applyAlert(ctx, tx, scope, thresholdKey{"container_down", row.name}, openAction, reason, 0); err != nil {
			return err
		}
		streak.open = true
	}
	e.containers[row.name] = streak
	return nil
}

func (s *Service) resolveContainers(ctx context.Context, tx *db.Tx, scope serverScope, e *evaluation, reason string) error {
	for name, streak := range e.containers {
		if streak.open {
			if err := s.applyAlert(ctx, tx, scope, thresholdKey{"container_down", name}, resolveAction, reason, 0); err != nil {
				return err
			}
		}
		delete(e.containers, name)
	}
	return nil
}
