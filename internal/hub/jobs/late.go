package jobs

import "time"

const (
	lateRuns  = 3
	lateAfter = 5 * time.Minute
)

// Late is a job that does not get its work done.
type Late struct {
	Name string
	Err  string // of the last run; empty when a run does not end
}

// Late returns the jobs that failed at least 3 times in a row over 5 minutes or longer, and those with a run 5 minutes
// past its time limit (S0-JOB-8). Runs and time before from do not count: the caller knows why jobs failed then.
// Undecided are the jobs that may become late and those that finished no run since the start of the hub.
func (r *Runner) Late(from time.Time) (late []Late, undecided []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	for _, e := range r.entries {
		found := Late{Name: e.job.Name}
		since, enough := e.expired, true
		switch {
		case !since.IsZero():
		case !e.failing.IsZero() && !e.job.OwnAlert:
			since, enough = e.failing, !e.last[0].IsZero() && !e.last[0].Before(from)
			found.Err = e.status.LastErr
		case e.status.LastFinish.IsZero():
			undecided = append(undecided, e.job.Name)
			continue
		default:
			continue
		}
		if since.Before(from) {
			since = from
		}
		if enough && now.Sub(since) >= lateAfter {
			late = append(late, found)
		} else {
			undecided = append(undecided, e.job.Name)
		}
	}
	return late, undecided
}
