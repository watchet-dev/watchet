package backups

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

const maintainedJob = "backups_maintained"

// maintainedRepos are the repositories to reconcile because their maintenance ended. Who reports the end, the reader of
// an agent's session or the gateway's sweeper of commands, must not wait until a storage was listed. A restart of the
// hub loses them to the hourly reconcile.
type maintainedRepos struct {
	mu  sync.Mutex
	ids map[string]struct{}
}

func (m *maintainedRepos) add(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ids == nil {
		m.ids = map[string]struct{}{}
	}
	m.ids[id] = struct{}{}
}

func (m *maintainedRepos) take() map[string]struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := m.ids
	m.ids = nil
	return ids
}

func (s *Service) registerMaintained(runner *jobs.Runner) error {
	s.reconcileSoon = func(ctx context.Context, repo string) {
		s.maintained.add(repo)
		// A runner that is busy with this job or has not started yet leaves the repository to the run of the next minute.
		go func() { _ = runner.RunNow(context.WithoutCancel(ctx), maintainedJob) }()
	}
	return runner.Register(jobs.Job{
		Name: maintainedJob, Schedule: jobs.Every(time.Minute), Timeout: 45 * time.Minute, Run: s.reconcileMaintained,
	})
}

func (s *Service) reconcileMaintained(ctx context.Context) error {
	var result error
	for ids := s.maintained.take(); len(ids) != 0 && ctx.Err() == nil; ids = s.maintained.take() {
		var records []policyRecord
		for id := range ids {
			record, err := policyRecordByID(ctx, s.db.Reader(), id)
			if errors.Is(err, db.ErrNotFound) {
				continue
			}
			if err != nil {
				return errors.Join(result, err)
			}
			records = append(records, record)
		}
		result = errors.Join(result, reconcileInTurn(ctx, records, ownBucketLimit, s.reconcileRepository))
	}
	return errors.Join(result, s.policy.flush(ctx))
}
