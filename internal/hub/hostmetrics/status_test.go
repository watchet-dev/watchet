package hostmetrics

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type fakeNetwork struct {
	online   bool
	duration time.Duration
}

func (f *fakeNetwork) Online() bool             { return f.online }
func (f *fakeNetwork) OnlineFor() time.Duration { return f.duration }

func testStatus(t *testing.T, d *db.DB, scope serverScope, want string) {
	t.Helper()
	row, err := readServer(t.Context(), d.Reader(), scope)
	if err != nil || row.status != want {
		t.Fatalf("status=%s, want %s: %v", row.status, want, err)
	}
}

func TestS3_ST_3_DeadlineStartGraceAndNetworkHold(t *testing.T) {
	// The agent sends no more often than it samples, so the slower of the two intervals sets the deadline.
	for _, tc := range []struct{ send, sample, deadline int }{{30, 10, 90}, {120, 10, 360}, {30, 60, 180}} {
		d, s, session, c := fixtureIngest(t, false)
		ctx := t.Context()
		scope := serverScope{"one", "server"}
		n := &fakeNetwork{true, 3 * time.Minute}
		s.network = n
		s.started = c.Now()
		if err := d.Write(ctx, func(tx *db.Tx) error {
			if _, err := tx.ExecContext(tx.Context(), `UPDATE servers SET send_interval_s=?,sample_interval_s=? WHERE id='server'`, tc.send, tc.sample); err != nil {
				return err
			}
			return s.write(tx, []*ingestItem{{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Add(5 * time.Minute).Unix()}}}}})
		}); err != nil {
			t.Fatal(err)
		}
		testStatus(t, d, scope, "online")
		if view, err := s.Latest(ctx, scope.workspace, scope.id); err != nil || view.OfflineAfter != tc.deadline {
			t.Fatalf("offline_after_s = %d, want %d: %v", view.OfflineAfter, tc.deadline, err)
		}
		if got := derivedMetricsFields(map[string]any{"send_interval_s": int64(tc.send), "sample_interval_s": int64(tc.sample)}); got["offline_after_s"] != tc.deadline {
			t.Fatalf("derived offline_after_s = %v, want %d", got["offline_after_s"], tc.deadline)
		}
		for _, step := range []struct {
			delay  time.Duration
			online bool
			stable time.Duration
			status string
		}{
			{89 * time.Second, true, 3 * time.Minute, "online"},
			{time.Duration(tc.deadline-89) * time.Second, true, 3 * time.Minute, "online"},
			{time.Second, false, 0, "online"},
			{time.Second, true, 119 * time.Second, "online"},
			{time.Second, true, 120 * time.Second, "offline"},
		} {
			c.Advance(step.delay)
			n.online, n.duration = step.online, step.stable
			if err := s.checkOffline(ctx); err != nil {
				t.Fatal(err)
			}
			testStatus(t, d, scope, step.status)
		}
	}
}

func TestS3_ST_3_HubPauseIsNotSilence(t *testing.T) {
	for name, back := range map[string]bool{"pause or step forward": false, "step back": true} {
		t.Run(name, func(t *testing.T) {
			d, s, session, c := fixtureIngest(t, false)
			ctx := t.Context()
			scope := serverScope{"one", "server"}
			s.network = &fakeNetwork{true, time.Hour}
			s.started = c.Now().Add(-time.Hour)
			s.lastCheck = c.Now()
			live := func() {
				t.Helper()
				if err := d.Write(ctx, func(tx *db.Tx) error {
					return s.write(tx, []*ingestItem{{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix()}}}}})
				}); err != nil {
					t.Fatal(err)
				}
			}
			check := func(want string) {
				t.Helper()
				if err := s.checkStatus(ctx); err != nil {
					t.Fatal(err)
				}
				testStatus(t, d, scope, want)
			}
			live()
			if back {
				// The fake clock only goes forward: leave the state of one that was 10 minutes ahead.
				s.lastCheck = c.Now().Add(10 * time.Minute)
				if err := d.Write(ctx, func(tx *db.Tx) error {
					_, err := tx.ExecContext(tx.Context(), `UPDATE servers SET last_sample_ms=? WHERE id=?`, s.lastCheck.UnixMilli(), scope.id)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				c.Advance(10 * time.Minute)
			}
			check("online")
			for range 8 {
				c.Advance(statusTick)
				check("online")
			}
			// A stamp from before the step back is later than now: it must not hide the silence after it.
			live()
			for range 9 {
				c.Advance(statusTick)
				check("online")
			}
			c.Advance(statusTick)
			check("offline")
		})
	}
}

// droppingNetwork is online for the first check only.
type droppingNetwork struct{ calls int }

func (f *droppingNetwork) Online() bool             { f.calls++; return f.calls == 1 }
func (f *droppingNetwork) OnlineFor() time.Duration { return 3 * time.Minute }

func TestS3_ST_3_NetworkDropWhileWriteQueued(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	s.started = c.Now()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		return s.write(tx, []*ingestItem{{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix()}}}}})
	}); err != nil {
		t.Fatal(err)
	}
	c.Advance(91 * time.Second)
	s.network = &droppingNetwork{}
	if err := s.checkOffline(ctx); err != nil {
		t.Fatal(err)
	}
	testStatus(t, d, scope, "online")
}

func TestS3_ST_4_S3_ING_6_RotationClearsState(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	sv := servers.New(d, c, s.alerts, nil, func() string { return "https://hub.example" }, "")
	if err := sv.RegisterTokenHook(s.rotateToken); err != nil {
		t.Fatal(err)
	}
	item := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix(), cpu: ptr(90.0)}}}}
	if err := d.Write(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{item}) }); err != nil {
		t.Fatal(err)
	}
	var issue servers.Enrollment
	if err := d.Write(ctx, func(tx *db.Tx) error {
		var err error
		issue, err = sv.Rotate(tx.Context(), tx, scope.workspace, scope.id, "fixture")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	testStatus(t, d, scope, "pending")
	if _, ok := s.latest[scope.id]; ok {
		t.Fatal("old cache survived rotation")
	}
	if _, err := sv.Enroll(ctx, issue.Code, "new fixture"); err != nil {
		t.Fatal(err)
	}
	c.Advance(10 * time.Second)
	if err := d.Reader().QueryRowContext(ctx, `SELECT token_gen FROM servers WHERE id=?`, scope.id).Scan(&session.peer.TokenGen); err != nil {
		t.Fatal(err)
	}
	item = &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix(), cpu: ptr(16.0)}}}}
	if err := d.Write(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{item}) }); err != nil {
		t.Fatal(err)
	}
	if got := s.latest[scope.id]; got.sample.cpu == nil || *got.sample.cpu != 16 {
		t.Fatal(got)
	}
	testStatus(t, d, scope, "online")
}

func TestS3_ST_5_S3_ST_6_S3_ST_7_S3_ALR_2_S3_ALR_3_StatusInvariant(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	n := &fakeNetwork{true, 3 * time.Minute}
	s.network = n
	s.started = c.Now().Add(-time.Hour)
	scope := serverScope{"one", "server"}
	active := true
	rng := rand.New(rand.NewPCG(5, 81))
	for i := range 100 {
		var err error
		switch rng.IntN(6) {
		case 0:
			if !active {
				continue
			}
			in := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix()}}}}
			err = d.Write(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{in, in}) })
		case 1:
			if !active {
				continue
			}
			before, readErr := readServer(ctx, d.Reader(), scope)
			if readErr != nil {
				t.Fatal(readErr)
			}
			in := &ingestItem{session: session, peer: session.peer, replay: true, receivedMS: c.Now().UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix() + 1}}}}
			if err = d.WriteLow(ctx, func(tx *db.Tx) error { return s.write(tx, []*ingestItem{in}) }); err != nil {
				t.Fatal(err)
			}
			after, readErr := readServer(ctx, d.Reader(), scope)
			if readErr != nil || after.status != before.status || !sameStamp(after.lastSampleMS, before.lastSampleMS) {
				t.Fatal(before, after, readErr)
			}
		case 2:
			c.Advance(2 * time.Minute)
			err = s.checkOffline(ctx)
		case 3:
			n.online = !n.online
		case 4:
			next := workspaces.Suspended
			if !active {
				next = workspaces.Active
			}
			active = !active
			err = d.Write(ctx, func(tx *db.Tx) error {
				ctx := tx.Context()
				if err := workspaces.SetStatus(ctx, tx, scope.workspace, next); err != nil {
					return err
				}
				w, err := workspaces.ByID(ctx, tx, scope.workspace)
				if err != nil {
					return err
				}
				return s.workspaceStatus(ctx, tx, w, "", next)
			})
		case 5:
			s.started = c.Now()
		}
		if err != nil {
			t.Fatal(i, err)
		}
		got, err := readServer(ctx, d.Reader(), scope)
		if err != nil {
			t.Fatal(err)
		}
		var open int
		if err := d.Reader().QueryRowContext(ctx, `SELECT count(*) FROM incidents WHERE source_id='server' AND state='open' AND kind='server_offline'`).Scan(&open); err != nil {
			t.Fatal(err)
		}
		if active && (got.status == "offline") != (open == 1) {
			t.Fatalf("step %d: status %s open=%d", i, got.status, open)
		}
	}
}

func sameStamp(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func TestS3_ST_5_S3_ST_7_ResumedWorkspaceAndDisabledRule(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	s.network = &fakeNetwork{true, 3 * time.Minute}
	s.started = c.Now().Add(-time.Hour)
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		ctx := tx.Context()
		if _, err := tx.ExecContext(ctx, `UPDATE alert_rules SET enabled=0 WHERE kind='server_offline'`); err != nil {
			return err
		}
		in := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().Add(-2 * time.Minute).UnixMilli(), samples: []sample{{metricRow: metricRow{ts: c.Now().Unix()}}}}
		if err := s.write(tx, []*ingestItem{in}); err != nil {
			return err
		}
		return s.workspaceStatus(ctx, tx, workspaces.Workspace{ID: scope.workspace}, workspaces.Suspended, workspaces.Active)
	}); err != nil {
		t.Fatal(err)
	}
	c.Advance(11*time.Minute - time.Second)
	if err := s.checkOffline(ctx); err != nil {
		t.Fatal(err)
	}
	testStatus(t, d, scope, "online")
	c.Advance(time.Second)
	if err := s.checkOffline(ctx); err != nil {
		t.Fatal(err)
	}
	testStatus(t, d, scope, "offline")
	var reason, url string
	if err := d.Reader().QueryRowContext(ctx, `SELECT last_reason,url FROM incidents WHERE kind='server_offline' AND state='open'`).Scan(&reason, &url); err != nil ||
		reason != "no data for 780 s" || url != "/w/one/servers/server" {
		t.Fatal(reason, url, err)
	}
}

func TestS3_ING_6_LatePublicationCannotRestoreDeletedState(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	ready, release := make(chan struct{}), make(chan struct{})
	completed := make(chan error, 1)
	go func() {
		completed <- d.Write(ctx, func(tx *db.Tx) error {
			tx.AfterCommit(func() { close(ready); <-release })
			s.publishStateAfterCommit(tx, map[string]latestObservation{
				session.peer.ServerID: {sample: metricRow{ts: c.Now().Unix()}},
			})
			return nil
		})
	}()
	defer close(release)
	select {
	case <-ready:
	case err := <-completed:
		t.Fatal(err)
	case <-time.After(time.Second):
		t.Fatal("write callback did not arrive")
	}
	if err := d.Write(ctx, func(tx *db.Tx) error { return s.purgeServer(tx.Context(), tx, "server") }); err != nil {
		t.Fatal(err)
	}
	release <- struct{}{}
	if err := <-completed; err != nil {
		t.Fatal(err)
	}
	if len(s.latest) != 0 {
		t.Fatal(s.latest)
	}
}
