package sites

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

func fixtureWriter(t *testing.T) (*db.DB, *resultWriter) {
	t.Helper()
	d := testDB(t)
	c := clock.NewFake(time.Unix(3600, 0))
	log := slog.New(slog.DiscardHandler)
	engine := alerting.New(d, c, log, func() string { return "" })
	if err := engine.RegisterSource("site", nil); err != nil {
		t.Fatal(err)
	}
	if err := engine.RegisterSource("ssl", nil); err != nil {
		t.Fatal(err)
	}
	if err := registerKinds(engine); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		s := testSite("site")
		s.LatencyThresholdMS = 100
		return insertSite(t.Context(), tx, "one", s)
	}); err != nil {
		t.Fatal(err)
	}
	return d, newResultWriter(d, c, log, engine)
}

func httpObservation(ts, rev int64, ok bool, latency int64) resultInput {
	res := probe.Result{StartMS: ts, OK: ok, LatencyMS: latency, StatusCode: 200}
	if !ok {
		res.StatusCode, res.Error = 503, "status 503"
	}
	return resultInput{workspace: "one", id: "site", rev: rev, http: res}
}

func TestS2_SM_1_S2_SM_2_StateTransitions(t *testing.T) {
	t.Parallel()
	for _, threshold := range []int{1, 2, 10} {
		t.Run(fmt.Sprint(threshold), func(t *testing.T) {
			s := testSite("site")
			s.FailThreshold, s.LatencyThresholdMS = threshold, 100
			state := State{Status: "unknown"}
			for range 3 {
				state, _ = advanceState(state, s, probe.Result{OK: true, LatencyMS: 110})
			}
			if state.Status != "degraded" || state.ConsecutiveSlow != 3 {
				t.Fatalf("slow checks: %+v", state)
			}
			for i := 1; i < threshold; i++ {
				state, _ = advanceState(state, s, probe.Result{Error: "timeout"})
				if state.Status != "degraded" || state.ConsecutiveFails != i || state.ConsecutiveSlow != 0 {
					t.Fatalf("failure %d: %+v", i, state)
				}
			}
			state, actions := advanceState(state, s, probe.Result{Error: "timeout"})
			if state.Status != "down" || len(actions) != 2 || actions[0].kind != "site_degraded" || actions[0].open ||
				actions[1].kind != "site_down" || !actions[1].open || actions[1].reason != "timeout" {
				t.Fatalf("threshold failure: %+v, %+v", state, actions)
			}
			state, actions = advanceState(state, s, probe.Result{OK: true, LatencyMS: 105})
			if state.Status != "up" || state.ConsecutiveFails != 0 || state.ConsecutiveSlow != 1 ||
				len(actions) != 1 || actions[0].kind != "site_down" || actions[0].open {
				t.Fatalf("recovery: %+v, %+v", state, actions)
			}
		})
	}
}

func TestS2_REV_1_S2_REV_2_S2_SM_3_S2_SM_4_S2_WR_1_S2_WR_2_Writes(t *testing.T) {
	t.Parallel()
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	var wait []<-chan resultCompletion
	for i, row := range []resultInput{
		httpObservation(3600000, 1, true, 4),
		httpObservation(3600000, 0, false, 19),
		httpObservation(3600000, 1, false, 19),
		httpObservation(3600000, 1, true, 4),
		{workspace: "one", id: "missing", rev: 1},
	} {
		if i == 2 {
			row.offline = true
		}
		done, err := writer.add(ctx, row)
		if err != nil {
			t.Fatal(err)
		}
		wait = append(wait, done)
	}
	if err := writer.batch.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"applied", "stored_uncounted", "stored_uncounted", "applied", "dropped"} {
		got := <-wait[i]
		if got.err != nil || got.outcome.disposition != want {
			t.Fatalf("result %d: %+v", i, got)
		}
		if i < 4 && got.outcome.check.TSMS != 3600000+int64(i) {
			t.Errorf("result %d timestamp: %d", i, got.outcome.check.TSMS)
		}
	}
	site, err := readSite(ctx, d.Reader(), "one", "site")
	if err != nil || site.Status != "up" || site.StatusSinceMS != 3600001 || site.ConsecutiveFails != 0 ||
		site.LastCountedMS == nil || *site.LastCountedMS != 3600000 {
		t.Fatalf("committed state: %+v, %v", site.State, err)
	}
	log, err := readStatuses(ctx, d.Reader(), "one", "site", 3600000, 3600020)
	if err != nil || len(log) != 2 || log[1].Status != "up" || log[1].TSMS != site.StatusSinceMS {
		t.Fatalf("committed status log: %v, %v", log, err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		return writer.setPaused(tx.Context(), tx, "one", "site", true)
	}); err != nil {
		t.Fatal(err)
	}
	site, err = readSite(ctx, d.Reader(), "one", "site")
	if err != nil || !site.Paused || site.Status != "paused" || site.ConfigRev != 2 || site.StatusSinceMS != 3600002 {
		t.Fatalf("pause was not persisted with revision: %+v, %v", site, err)
	}
}

func TestS2_SM_5_S2_SM_6_StateIncidentInvariant(t *testing.T) {
	t.Parallel()
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	rnd := rand.New(rand.NewPCG(5, 81))
	var stamp int64
	for i := range 200 {
		action := rnd.IntN(7)
		err := d.Write(ctx, func(tx *db.Tx) error {
			s, err := readSite(ctx, tx, "one", "site")
			if err != nil {
				return err
			}
			switch action {
			case 3, 4:
				return writer.setPaused(ctx, tx, "one", "site", action == 3)
			case 5:
				_, err := tx.ExecContext(ctx, "UPDATE sites SET config_rev=config_rev+1 WHERE workspace_id=? AND id=?", "one", "site")
				return err
			}
			stamp++
			rev := s.ConfigRev
			if action == 6 {
				rev--
			}
			res := httpObservation(4000000+stamp, rev, action != 0, 20)
			if action == 1 {
				res.http.LatencyMS = 102
			}
			_, err = writer.apply(ctx, tx, res)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		s, err := readSite(ctx, d.Reader(), "one", "site")
		if err != nil {
			t.Fatal(err)
		}
		var down, degraded int
		if err := d.Reader().QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE kind='site_down'),count(*) FILTER (WHERE kind='site_degraded')
 FROM incidents WHERE source_type='site' AND source_id='site' AND state='open' AND url='/w/one/sites/site'`).Scan(&down, &degraded); err != nil {
			t.Fatal(err)
		}
		if s.Paused != (s.Status == "paused") || down > 1 || degraded > 1 ||
			(down == 1) != (s.Status == "down") || degraded == 1 && s.Status != "degraded" {
			t.Fatalf("step %d: paused=%v, state=%s, down=%d, degraded=%d", i, s.Paused, s.Status, down, degraded)
		}
	}
}

func TestS2_WR_3_S2_WR_4_QueueAndRowFailure(t *testing.T) {
	t.Parallel()
	_, writer := fixtureWriter(t)
	ctx := context.Background()
	bad, err := writer.add(ctx, httpObservation(8000000, 1, false, -1))
	if err != nil {
		t.Fatal(err)
	}
	good, err := writer.add(ctx, httpObservation(8000001, 1, true, 3))
	if err != nil {
		t.Fatal(err)
	}
	for range 1998 {
		_, err := writer.add(ctx, resultInput{workspace: "one", id: "missing"})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.add(ctx, httpObservation(8000002, 1, true, 3)); !errors.Is(err, db.ErrBusy) {
		t.Fatalf("full queue: %v", err)
	}
	if writer.dropped.Load() != 1 {
		t.Fatal("queue drop not counted")
	}
	if err := writer.batch.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if failed, saved := <-bad, <-good; failed.err == nil || saved.err != nil || saved.outcome.disposition != "applied" {
		t.Fatalf("individual retry: failed=%+v, saved=%+v", failed, saved)
	}
}

func TestS2_SSL_0_S2_REV_2_CertificateCommit(t *testing.T) {
	t.Parallel()
	d, writer := fixtureWriter(t)
	ctx := t.Context()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		return insertTarget(ctx, tx, "one", SSLTarget{ID: "ssl", Host: "example.test", Port: 443, Enabled: true})
	}); err != nil {
		t.Fatal(err)
	}
	for i, step := range []struct {
		serial string
		days   int
		rev    int64
		want   string
		open   int
	}{
		{"one", 13, 1, applied, 1},
		{"stale", 90, 0, resultDropped, 1},
		{"two", 90, 1, applied, 0},
	} {
		var got resultOutcome
		if err := d.Write(ctx, func(tx *db.Tx) error {
			now := tx.Now()
			r := probe.TLSResult{
				CheckedMS: 3600000 + int64(i), Connected: true, Serial: step.serial,
				NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(0, 0, step.days), ChainValid: true, HostnameOK: true,
			}
			var err error
			got, err = writer.apply(tx.Context(), tx, resultInput{workspace: "one", id: "ssl", rev: step.rev, tls: &r})
			return err
		}); err != nil || got.disposition != step.want {
			t.Fatalf("certificate write: %s, %v", got.disposition, err)
		}
		var count int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM incidents WHERE kind='ssl_expiry' AND state='open'").Scan(&count); err != nil || count != step.open {
			t.Fatalf("expiry incidents: %d, %v", count, err)
		}
	}
	tls, err := readTarget(ctx, d.Reader(), "one", "ssl")
	if err != nil || tls.Serial != "two" {
		t.Fatalf("cert renewal not saved: %q, %v", tls.Serial, err)
	}
}
