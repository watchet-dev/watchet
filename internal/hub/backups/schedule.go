package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"math"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	missedPeriod = 7 * 24 * time.Hour
	minimumGrace = 2 * time.Hour
)

type scheduleJob struct {
	job, workspace, slug, server, serverName, source, label, expression string
	from, checked                                                       int64
	timeout                                                             int
	enabled, present, active                                            bool
}

// ValidateSchedule checks a backup schedule. Schedules and the maintenance slot are UTC whatever zone the agent
// reports (S5-SCH-1).
func ValidateSchedule(expression string, now time.Time) error {
	schedule, err := jobs.Cron(expression, time.UTC)
	if err != nil {
		return ErrBadBackup
	}
	if next := schedule.Next(now); next.IsZero() || next.After(now.AddDate(0, 0, 366)) {
		return ErrBadBackup // no run within a year, as for self-backups (S0-SET-1)
	}
	end := now.AddDate(0, 0, 30)
	for slot := schedule.Next(now); !slot.IsZero() && !slot.After(end); {
		next := schedule.Next(slot)
		if !next.IsZero() && !next.After(end) && next.Sub(slot) < time.Hour {
			return ErrBadBackup
		}
		slot = next
	}
	return nil
}

func LatestSlot(expression string, now time.Time) time.Time {
	schedule, err := jobs.Cron(expression, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return latestSlot(schedule, now)
}

func latestSlot(schedule jobs.Schedule, now time.Time) time.Time {
	// Try short ranges first so hourly jobs do not replay months of occurrences.
	for lookback := time.Hour; lookback <= 8*366*24*time.Hour; lookback *= 2 {
		next := schedule.Next(now.Add(-lookback))
		if next.IsZero() || next.After(now) {
			continue
		}
		latest := next
		for next = schedule.Next(latest); !next.IsZero() && !next.After(now); next = schedule.Next(latest) {
			latest = next
		}
		return latest
	}
	return time.Time{}
}

func SlotJitter(job string, slot time.Time) time.Duration {
	hash := fnv.New64a()
	_, _ = fmt.Fprintf(hash, "%s:%d", job, slot.UnixMilli())
	return time.Duration(hash.Sum64()%300) * time.Second
}

func slotDeadline(schedule jobs.Schedule, slot time.Time) time.Time {
	return slot.Add(max(schedule.Next(slot).Sub(slot)/2, minimumGrace))
}

func (s *Service) Schedule(ctx context.Context) error {
	keys, err := schedulableJobs(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	return jobs.Each(ctx, keys, scheduleJob.name, func(ctx context.Context, key scheduleJob) error {
		return s.db.Write(ctx, func(tx *db.Tx) error { return s.claimSlot(ctx, tx, key.workspace, key.job) })
	})
}

func (j scheduleJob) name() string { return "backup job " + j.job }

func (s *Service) claimSlot(ctx context.Context, tx *db.Tx, workspace, id string) error {
	job, err := scheduleJobByID(ctx, tx, workspace, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil || !job.active || !job.enabled || !job.present {
		return err
	}
	schedule, err := jobs.Cron(job.expression, time.UTC)
	if err != nil {
		slog.WarnContext(ctx, "invalid stored backup schedule", "job_id", id, "error", err)
		return nil
	}
	now := tx.Now()
	slot := latestSlot(schedule, now)
	if slot.IsZero() || slot.UnixMilli() < job.from || now.Before(slot.Add(SlotJitter(id, slot))) || !now.Before(slotDeadline(schedule, slot)) {
		return nil
	}
	if claimed, err := slotClaimed(ctx, tx, id, slot.UnixMilli()); err != nil || claimed {
		return err
	}
	stamp := slot.UnixMilli()
	refused, err := hubStorageRefused(ctx, tx, workspace)
	if err != nil || refused {
		return errors.Join(err, s.refuseRun(ctx, tx, job, stamp, refused))
	}
	_, err = s.queueRun(ctx, tx, job, &stamp, nil, slotDeadline(schedule, slot))
	return err
}

// refuseRun records the run of a slot whose dumps would go to hub storage while it is off for the workspace
// (S14-HST-2): failed at once and sent to no agent, its job's backup_failed alert naming the reason.
func (s *Service) refuseRun(ctx context.Context, tx *db.Tx, job scheduleJob, slot int64, refused bool) error {
	if !refused {
		return nil
	}
	// No command goes out: the run's own id keeps command_id unique and matches no agent's result.
	id := db.NewID(s.clock)
	run := Run{ID: id, JobID: job.job, Trigger: "schedule", SlotMS: &slot, CommandID: id, CreatedMS: tx.Now().UnixMilli()}
	if err := insertRun(ctx, tx, run); err != nil {
		return err
	}
	run.Status, run.Error = "failed", ErrHubStorageOff.Error()
	if err := finishRun(ctx, tx, run); err != nil {
		return err
	}
	return s.policy.alerts.Open(ctx, tx, jobEvent(job, "backup_failed", run.Error))
}

func (s *Service) RunNow(ctx context.Context, workspace, id string, requestID *string) (run Run, reused bool, err error) {
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		var err error
		run, reused, err = s.RunNowTx(ctx, tx, workspace, id, requestID)
		return err
	})
	return run, reused, err
}

func (s *Service) RunNowTx(ctx context.Context, tx *db.Tx, workspace, id string, requestID *string) (Run, bool, error) {
	job, err := scheduleJobByID(ctx, tx, workspace, id)
	if err != nil {
		return Run{}, false, err
	}
	if requestID != nil {
		prior, err := runByRequest(ctx, tx, id, *requestID)
		if err == nil {
			run, err := ReadRun(ctx, tx, workspace, prior)
			return run, true, err
		}
		if !errors.Is(err, db.ErrNotFound) {
			return Run{}, false, err
		}
	}
	if !job.active || !job.present {
		return Run{}, false, ErrInvalidState
	}
	refused, err := hubStorageRefused(ctx, tx, workspace)
	if err != nil {
		return Run{}, false, err
	}
	if refused {
		return Run{}, false, ErrHubStorageOff
	}
	active, err := runningJob(ctx, tx, id)
	if err != nil {
		return Run{}, false, err
	}
	if active {
		return Run{}, false, ErrBackupRunning
	}
	run, err := s.queueRun(ctx, tx, job, nil, requestID, time.Time{})
	return run, false, err
}

func (s *Service) queueRun(ctx context.Context, tx *db.Tx, job scheduleJob, slot *int64, request *string, until time.Time) (Run, error) {
	run := Run{ID: db.NewID(s.clock), JobID: job.job, Trigger: "manual", SlotMS: slot, RequestID: request, Status: "queued", CreatedMS: tx.Now().UnixMilli()}
	if slot != nil {
		run.Trigger = "schedule"
	}
	args := struct {
		RunID  string `json:"run_id"`
		JobID  string `json:"job_id"`
		Source string `json:"source"`
		Slot   *int64 `json:"slot_ms"`
	}{RunID: run.ID, JobID: job.job, Source: job.source, Slot: slot}
	command, err := s.gateway.SendTx(ctx, tx, job.server, runCommand, args, gateway.SendOpts{TimeoutS: job.timeout, Redeliver: slot != nil, Until: until})
	if err != nil {
		return Run{}, err
	}
	run.CommandID = command
	return run, insertRun(ctx, tx, run)
}

func (s *Service) onRunProgress(event gateway.ProgressEvent) {
	var value struct{ State string }
	if json.Unmarshal(event.Data, &value) != nil || value.State != "running" {
		return
	}
	ctx, cancel := clock.WithTimeout(context.Background(), clock.Real(), 5*time.Second)
	defer cancel()
	if err := s.db.WriteLow(ctx, func(tx *db.Tx) error { return startRun(ctx, tx, event.ID, event.At.UnixMilli()) }); err != nil {
		slog.WarnContext(ctx, "cannot record backup progress", "command_id", event.ID, "error", err)
	}
}

func (s *Service) CheckMissed(ctx context.Context) error {
	keys, err := schedulableJobs(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	return jobs.Each(ctx, keys, scheduleJob.name, func(ctx context.Context, key scheduleJob) error {
		return s.db.WriteLow(ctx, func(tx *db.Tx) error { return s.checkJobMissed(ctx, tx, key) })
	})
}

func (s *Service) checkJobMissed(ctx context.Context, tx *db.Tx, key scheduleJob) error {
	job, err := scheduleJobByID(ctx, tx, key.workspace, key.job)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil || !job.active || !job.enabled || !job.present {
		return err
	}
	schedule, err := jobs.Cron(job.expression, time.UTC)
	if err != nil {
		slog.WarnContext(ctx, "invalid stored backup schedule", "job_id", job.job, "error", err)
		return nil
	}
	now := tx.Now()
	for slot := firstUnchecked(schedule, job, now); !slot.IsZero() && !slot.After(now); slot = schedule.Next(slot) {
		deadline := slotDeadline(schedule, slot)
		if deadline.After(now) {
			break
		}
		satisfied, err := satisfiedSlot(ctx, tx, job.job, slot.UnixMilli(), deadline.UnixMilli())
		if err != nil {
			return err
		}
		if !satisfied {
			reason := "backup due at " + slot.UTC().Format("2006-01-02 15:04 MST") + " did not complete"
			if err := s.policy.alerts.Open(ctx, tx, jobEvent(job, "backup_missed", reason)); err != nil {
				return err
			}
		}
		if err := markSlotChecked(ctx, tx, job.job, slot.UnixMilli(), satisfied); err != nil {
			return err
		}
	}
	return nil
}

// workspaceChanged keeps the missed detector from reporting the slots of a pause once the workspace is active again
// (S5-SCH-5).
func (s *Service) workspaceChanged(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, _, to workspaces.Status) error {
	if to != workspaces.Active {
		return nil
	}
	return skipPausedSlots(ctx, tx, ws.ID)
}

// firstUnchecked is the first slot of the job that the missed detector still has to check: one whose grace ended
// within the last missedPeriod or has not ended yet. The grace of a rare schedule is longer than missedPeriod, so the
// slot itself may be older.
func firstUnchecked(schedule jobs.Schedule, job scheduleJob, now time.Time) time.Time {
	oldest := now.Add(-missedPeriod)
	after := max(job.checked, job.from-1)
	// The grace of every slot before this one ended by then.
	if latest := latestSlot(schedule, oldest.Add(-minimumGrace)); !latest.IsZero() {
		after = max(after, latest.UnixMilli()-1)
	}
	slot := schedule.Next(time.UnixMilli(after))
	for !slot.IsZero() && slotDeadline(schedule, slot).Before(oldest) {
		slot = schedule.Next(slot)
	}
	return slot
}

// runsInUse says which runs of a job claimSlot and checkJobMissed may still read: the run of a slot at or
// after slot, and a success finished at or after finished.
type runsInUse struct{ slot, finished int64 }

func (k runsInUse) holds(run expiredRun) bool {
	return (run.slot.Valid && run.slot.Int64 >= k.slot) || (run.success && run.finished.Valid && run.finished.Int64 >= k.finished)
}

// runsInUseAt keeps the run of the latest slot until its grace ends, so a pruned row cannot let the slot be
// claimed again, and the successes that can still satisfy a slot the missed detector has not checked yet.
func runsInUseAt(ctx context.Context, q db.Querier, now time.Time) (map[string]runsInUse, error) {
	list, err := enabledScheduleJobs(ctx, q)
	if err != nil {
		return nil, err
	}
	keep := make(map[string]runsInUse, len(list))
	for _, job := range list {
		schedule, err := jobs.Cron(job.expression, time.UTC)
		if err != nil {
			continue
		}
		k := runsInUse{slot: math.MaxInt64, finished: math.MaxInt64}
		if slot := latestSlot(schedule, now); !slot.IsZero() && now.Before(slotDeadline(schedule, slot)) {
			k.slot = slot.UnixMilli()
		}
		if next := firstUnchecked(schedule, job, now); !next.IsZero() {
			k.finished = next.UnixMilli()
		}
		keep[job.job] = k
	}
	return keep, nil
}
