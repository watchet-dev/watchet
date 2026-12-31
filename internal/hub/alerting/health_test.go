package alerting

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

type healthFixture struct {
	*muteFixture
	direct int
	refuse error
}

func newHealthFixture(t *testing.T) *healthFixture {
	t.Helper()
	f := &healthFixture{muteFixture: newMuteFixture(t)}
	f.sql(`INSERT INTO notification_channels (id, name, type, is_default, config, created, updated)
		VALUES ('hub-channel', 'Hub', 'telegram', 1, 'fixture', 0, 0)`)
	f.engine.SetNotifierLookup(func(context.Context, string, Message) error {
		f.direct++
		return f.refuse
	})
	return f
}

// check runs the minute job with the given components failing; "database" fails the database itself.
func (f *healthFixture) check(failed ...string) error {
	f.clock.Advance(time.Minute)
	s := health.Snapshot{DBOK: true, Components: map[string]health.Component{"disk": {OK: true}, "db_integrity": {OK: true}}}
	for _, name := range failed {
		if name == "database" {
			s.DBOK = false
		} else {
			s.Components[name] = health.Component{Detail: name + " broke"}
		}
	}
	return f.engine.hubHealth(f.t.Context(), s)
}

func (f *healthFixture) log(step string, want ...string) {
	f.t.Helper()
	got, err := queryStrings(f.t.Context(), f.db.Reader(), `SELECT n.event || ' ' || i.detail_id FROM notifications_log n
		JOIN incidents i ON i.id = n.incident_id ORDER BY n.rowid`)
	if err != nil || !slices.Equal(got, want) {
		f.t.Fatalf("%s: messages %v, %v, want %v", step, got, err, want)
	}
}

func TestS1_ENG_17_EveryComponentHasItsIncident(t *testing.T) {
	t.Parallel()
	f := newHealthFixture(t)
	run := func(failed ...string) {
		t.Helper()
		if err := f.check(failed...); err != nil {
			t.Fatal(err)
		}
		f.delivered()
	}
	run("disk")
	run("disk")
	f.log("the first failure", "opened disk")
	run("disk", "db_integrity")
	f.log("a second failure", "opened disk", "opened db_integrity")
	run("db_integrity")
	f.log("one is over", "opened disk", "opened db_integrity", "resolved disk")
	if n := f.count("kind = 'hub_health' AND state = 'open' AND detail_id = 'db_integrity' AND last_reason = 'db_integrity broke'"); n != 1 {
		t.Fatalf("open incidents of the other component = %d", n)
	}
}

// TestS1_ENG_17_OldIncidentOfTheWholeHub: the incident an earlier version left open closes once: without a word when a
// component still fails, with "works again" otherwise.
func TestS1_ENG_17_OldIncidentOfTheWholeHub(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		failed, want []string
	}{
		{[]string{"disk"}, []string{"opened ", "opened disk"}},
		{nil, []string{"opened ", "resolved "}},
	} {
		f := newHealthFixture(t)
		f.write(func(ctx context.Context, tx *db.Tx) error {
			return f.engine.Open(ctx, tx, healthEvent("", "disk: disk broke"))
		})
		f.delivered()
		for range 2 {
			if err := f.check(tc.failed...); err != nil {
				t.Fatal(err)
			}
		}
		f.log("after the update", tc.want...)
		if n := f.count("kind = 'hub_health' AND state = 'open' AND detail_id = ''"); n != 0 {
			t.Fatal("the old incident stayed open")
		}
	}
}

// TestS1_ENG_21_LateJobs: a late job has an incident of its own, which ends only when the job works again.
func TestS1_ENG_21_LateJobs(t *testing.T) {
	t.Parallel()
	f := newHealthFixture(t)
	var late []jobs.Late
	var undecided []string
	var since time.Time
	f.engine.lateJobs = func(from time.Time) ([]jobs.Late, []string) {
		since = from
		return late, undecided
	}
	run := func(failed ...string) {
		t.Helper()
		if err := f.check(failed...); err != nil {
			t.Fatal(err)
		}
		f.delivered()
	}
	undecided = []string{"reports"}
	run()
	f.log("a job that may become late")
	late, undecided = []jobs.Late{{Name: "reports", Err: "refused\nand 2 more"}, {Name: "domain_expiry"}}, nil
	run()
	run("disk")
	f.log("late jobs and a component", "opened job:domain_expiry", "opened job:reports", "opened disk")
	if n := f.count("detail_id = 'job:reports' AND last_reason = 'every run of the job fails: refused, and 2 more'"); n != 1 {
		t.Fatalf("incidents with the error of the job = %d", n)
	}
	if !since.IsZero() {
		t.Fatalf("failures count from %v without a failing database", since)
	}
	late, undecided = nil, []string{"reports"}
	run("disk", "database")
	f.log("one works again", "opened job:domain_expiry", "opened job:reports", "opened disk", "resolved job:domain_expiry", "opened database")
	if !since.Equal(f.clock.Now()) {
		t.Fatalf("failures count from %v while the database fails", since)
	}
}

func TestS1_ENG_18_StuckWriter(t *testing.T) {
	t.Parallel()
	f := newHealthFixture(t)
	f.engine.healthWait = 50 * time.Millisecond
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- f.db.Write(context.WithoutCancel(t.Context()), func(*db.Tx) error { close(entered); <-release; return nil })
	}()
	<-entered
	step := func(name string, direct int, failed ...string) {
		t.Helper()
		if err := f.check(failed...); !errors.Is(err, errWriterStuck) || f.direct != direct {
			t.Fatalf("%s: %v, %d direct messages, want %d", name, err, f.direct, direct)
		}
	}
	step("one long transaction", 0)
	f.refuse = errors.New("no connection")
	step("the channel refuses", 1, "database")
	f.refuse = nil
	step("tried again a minute later", 2, "database")
	step("once an hour", 2, "database")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); f.engine.healthWriting.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the write left behind did not end")
		}
	}
	f.engine.healthWait = 30 * time.Second
	if err := f.check(); err != nil {
		t.Fatal(err)
	}
}
