package backups

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

type Retention struct {
	Last    int `json:"last"`
	Daily   int `json:"daily"`
	Weekly  int `json:"weekly"`
	Monthly int `json:"monthly"`
}

func (r Retention) Valid() bool {
	return min(r.Last, r.Daily, r.Weekly, r.Monthly) >= 0 && max(r.Last, r.Daily, r.Weekly, r.Monthly) <= 1000 && r != (Retention{})
}

func (r Retention) json() string {
	value, _ := json.Marshal(r)
	return string(value)
}

func (r Retention) maximum(other Retention) Retention {
	return Retention{Last: max(r.Last, other.Last), Daily: max(r.Daily, other.Daily), Weekly: max(r.Weekly, other.Weekly), Monthly: max(r.Monthly, other.Monthly)}
}

type JobPatch struct {
	Enabled   *bool
	Schedule  *string
	Retention *Retention
	TimeoutS  *int
	// Label is trimmed by the caller; an empty string clears it.
	Label *string
	// ShrinkAlert turns the dump shrink alert on or off (S14-SHR-1).
	ShrinkAlert *bool
}

type fieldChange[T any] struct {
	From T `json:"from"`
	To   T `json:"to"`
}

type jobUpdateMeta struct {
	Fields    []string                `json:"fields"`
	Enabled   *fieldChange[bool]      `json:"enabled,omitempty"`
	Schedule  *fieldChange[string]    `json:"schedule,omitempty"`
	Retention *fieldChange[Retention] `json:"retention,omitempty"`
	TimeoutS  *fieldChange[int]       `json:"timeout_s,omitempty"`
	Label     *fieldChange[*string]   `json:"label,omitempty"`
	Shrink    *fieldChange[bool]      `json:"shrink_alert,omitempty"`
}

func (s *Service) UpdateJob(ctx context.Context, workspace, id, actor string, patch JobPatch) (Job, error) {
	var job Job
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		var err error
		job, err = s.UpdateJobTx(ctx, tx, workspace, id, actor, patch)
		return err
	})
	return job, err
}

func (s *Service) UpdateJobTx(ctx context.Context, tx *db.Tx, workspace, id, actor string, patch JobPatch) (Job, error) {
	job, err := ReadJob(ctx, tx, workspace, id)
	if err != nil {
		return Job{}, err
	}
	identity, err := scheduleJobByID(ctx, tx, workspace, id)
	if err != nil {
		return Job{}, err
	}
	if patch.Enabled != nil && *patch.Enabled && !identity.present {
		return Job{}, ErrInvalidState
	}
	if patch.Schedule != nil && (len(*patch.Schedule) < 9 || len(*patch.Schedule) > 100 ||
		ValidateSchedule(*patch.Schedule, tx.Now()) != nil) {
		return Job{}, ErrBadBackup
	}
	if patch.Retention != nil && !patch.Retention.Valid() || patch.TimeoutS != nil && (*patch.TimeoutS < 60 || *patch.TimeoutS > 21600) {
		return Job{}, ErrBadBackup
	}
	if patch.Label != nil && utf8.RuneCountInString(*patch.Label) > 80 {
		return Job{}, ErrBadBackup
	}
	meta := jobUpdateMeta{}
	if patch.Enabled != nil && *patch.Enabled != job.Enabled {
		meta.Fields = append(meta.Fields, "enabled")
		meta.Enabled = &fieldChange[bool]{From: job.Enabled, To: *patch.Enabled}
		job.Enabled = *patch.Enabled
		if job.Enabled {
			now := tx.Now().UnixMilli()
			job.EnabledMS, job.ScheduleFromMS, job.MissedCheckedMS = &now, now, now
		} else if err := s.policy.alerts.ResolveAll(ctx, tx, "backup_job", id, "backup job disabled"); err != nil {
			return Job{}, err
		}
	}
	if patch.Schedule != nil && *patch.Schedule != job.Schedule {
		meta.Fields = append(meta.Fields, "schedule")
		meta.Schedule = &fieldChange[string]{From: job.Schedule, To: *patch.Schedule}
		job.Schedule, job.ScheduleFromMS, job.MissedCheckedMS = *patch.Schedule, tx.Now().UnixMilli(), tx.Now().UnixMilli()
	}
	if patch.TimeoutS != nil && *patch.TimeoutS != job.TimeoutS {
		meta.Fields = append(meta.Fields, "timeout_s")
		meta.TimeoutS = &fieldChange[int]{From: job.TimeoutS, To: *patch.TimeoutS}
		job.TimeoutS = *patch.TimeoutS
	}
	if patch.Label != nil {
		var label *string
		if *patch.Label != "" {
			label = patch.Label
		}
		if !equalLabel(label, job.Label) {
			meta.Fields = append(meta.Fields, "label")
			meta.Label = &fieldChange[*string]{From: job.Label, To: label}
			job.Label = label
		}
	}
	if patch.ShrinkAlert != nil && *patch.ShrinkAlert != job.ShrinkAlert {
		meta.Fields = append(meta.Fields, "shrink_alert")
		meta.Shrink = &fieldChange[bool]{From: job.ShrinkAlert, To: *patch.ShrinkAlert}
		job.ShrinkAlert = *patch.ShrinkAlert
	}
	if patch.Retention != nil {
		changed, err := s.updateRetention(ctx, tx, identity, &job, *patch.Retention)
		if err != nil {
			return Job{}, err
		}
		if changed != nil {
			meta.Fields = append(meta.Fields, "retention")
			meta.Retention = changed
		}
	}
	if len(meta.Fields) == 0 {
		return job, nil
	}
	job.Updated = tx.Now().UnixMilli()
	if err := storeJobSettings(ctx, tx, job); err != nil {
		return Job{}, err
	}
	if meta.Retention != nil {
		if err := s.refreshMaintenance(ctx, tx, workspace, identity.server); err != nil {
			return Job{}, err
		}
	}
	if err := access.Audit(ctx, tx, access.Entry{
		Actor: actor, WorkspaceID: &workspace, TargetType: "backup_job", TargetID: id,
		Action: "backup_job.update", Meta: meta,
	}); err != nil {
		return Job{}, err
	}
	return job, nil
}

func (s *Service) updateRetention(ctx context.Context, tx *db.Tx, identity scheduleJob, job *Job, requested Retention) (*fieldChange[Retention], error) {
	var old Retention
	if err := json.Unmarshal([]byte(job.Retention), &old); err != nil {
		return nil, err
	}
	if job.RetentionPending != nil {
		var pending Retention
		if err := json.Unmarshal([]byte(*job.RetentionPending), &pending); err != nil {
			return nil, err
		}
		if requested == pending {
			return nil, nil
		}
	}
	if old == requested && job.RetentionPending == nil {
		return nil, nil
	}
	change := &fieldChange[Retention]{From: old, To: requested}
	maximum := old.maximum(requested)
	job.Retention = maximum.json()
	if maximum == requested {
		job.RetentionPending, job.RetentionEffectiveMS = nil, nil
		return change, nil
	}
	if err := access.MayDelete(ctx); err != nil { // a shorter retention deletes dumps (S26-ACC-5)
		return nil, err
	}
	newValue := requested.json()
	effective := tx.Now().Add(7 * 24 * time.Hour).UnixMilli()
	job.RetentionPending, job.RetentionEffectiveMS = &newValue, &effective
	event := jobEvent(identity, "backup_retention_lowered", "retention will decrease on "+time.UnixMilli(effective).UTC().Format("2006-01-02 15:04 MST"))
	event.Severity = alerting.Info
	return change, s.policy.alerts.Notify(ctx, tx, event)
}

func (s *Service) CancelPendingRetention(ctx context.Context, workspace, id, actor string) (Job, error) {
	var job Job
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		var err error
		job, err = s.CancelPendingRetentionTx(ctx, tx, workspace, id, actor)
		return err
	})
	return job, err
}

func (s *Service) CancelPendingRetentionTx(ctx context.Context, tx *db.Tx, workspace, id, actor string) (Job, error) {
	job, err := ReadJob(ctx, tx, workspace, id)
	if err != nil {
		return Job{}, err
	}
	if job.RetentionPending == nil {
		return Job{}, ErrInvalidState
	}
	var retention Retention
	if err := json.Unmarshal([]byte(*job.RetentionPending), &retention); err != nil {
		return Job{}, err
	}
	job.RetentionPending, job.RetentionEffectiveMS, job.Updated = nil, nil, tx.Now().UnixMilli()
	if err := storeJobSettings(ctx, tx, job); err != nil {
		return Job{}, err
	}
	return job, access.Audit(ctx, tx, access.Entry{
		Actor: actor, WorkspaceID: &workspace, TargetType: "backup_job", TargetID: id,
		Action: "backup_job.cancel_pending", Meta: struct {
			Pending Retention `json:"retention_pending"`
		}{Pending: retention},
	})
}

func (s *Service) ApplyPendingRetention(ctx context.Context) error {
	keys, err := dueRetentionJobs(ctx, s.db.Reader(), s.clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	return jobs.Each(ctx, keys, scheduleJob.name, func(ctx context.Context, key scheduleJob) error {
		return s.db.WriteLow(ctx, func(tx *db.Tx) error { return applyRetention(ctx, tx, key) })
	})
}

func applyRetention(ctx context.Context, tx *db.Tx, key scheduleJob) error {
	job, err := ReadJob(ctx, tx, key.workspace, key.job)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil || job.RetentionPending == nil || *job.RetentionEffectiveMS > tx.Now().UnixMilli() {
		return err
	}
	var change fieldChange[Retention]
	if err := json.Unmarshal([]byte(job.Retention), &change.From); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(*job.RetentionPending), &change.To); err != nil {
		return err
	}
	job.Retention, job.RetentionPending, job.RetentionEffectiveMS, job.Updated = *job.RetentionPending, nil, nil, tx.Now().UnixMilli()
	if err := storeJobSettings(ctx, tx, job); err != nil {
		return err
	}
	return access.Audit(ctx, tx, access.Entry{
		Actor: "system", WorkspaceID: &key.workspace, TargetType: "backup_job", TargetID: key.job,
		Action: "backup_job.retention_applied", Meta: change,
	})
}

func equalLabel(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
