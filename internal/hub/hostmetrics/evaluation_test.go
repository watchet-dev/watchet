package hostmetrics

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS3_THR_2_S3_THR_4_StreakBoundaries(t *testing.T) {
	var streak thresholdStreak
	for _, test := range []struct {
		ts        int64
		value     float64
		threshold float64
		duration  int
		action    streakAction
	}{
		{1, 92, 90, 20, noAction},
		{21, 93, 90, 20, openAction},
		{22, 85, 90, 20, noAction},
		{23, 86, 90, 20, noAction},
		{24, 85, 90, 20, noAction},
		{25, 85, 90, 20, resolveAction},
		{40, 95, 90, 20, noAction},
		{61, 95, 90, 20, noAction},
		{80, 95, 90, 20, noAction},
		{81, 95, 89, 20, noAction},
		{101, 95, 89, 20, openAction},
		{102, 1, 3, 20, noAction},
		{103, 0, 3, 20, noAction},
		{104, 0, 3, 20, resolveAction},
	} {
		if action := streak.observe(test.ts, test.value, test.threshold, max(0, test.threshold-5), test.duration, 10); action != test.action {
			t.Fatalf("reading %+v: %v vs %v", test, action, streak)
		}
	}
}

func TestS3_THR_1_S3_THR_3_S3_THR_5_S3_THR_6_S3_THR_7_S3_ING_5_ThresholdIntegration(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `UPDATE servers SET host_info='{"cores":4}' WHERE id='server'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	now := c.Now().Unix()
	disk := []observedDisk{{Mount: "/", Used: ptr(int64(92)), Avail: ptr(int64(8)), Total: ptr(int64(100))}}
	observe := func(ts int64, obs sample) {
		t.Helper()
		obs.ts = ts
		in := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{obs}}
		writeEvaluationFixture(t, d, s, in)
	}
	reason := func(kind string) string {
		t.Helper()
		var reason string
		if err := d.Reader().QueryRowContext(ctx, `SELECT last_reason FROM incidents WHERE source_id=? AND kind=? ORDER BY id DESC LIMIT 1`, scope.id, kind).Scan(&reason); err != nil {
			t.Fatal(err)
		}
		return reason
	}
	observe(now, sample{disks: disk})
	if got := reason("disk"); got != "/ at 92.0% (threshold 90%)" {
		t.Fatal(got)
	}
	observe(now+10, sample{disks: []observedDisk{}, partial: true})
	if got := reason("disk"); got != "/ at 92.0% (threshold 90%)" {
		t.Fatal(got)
	}
	observe(now-10, sample{disks: []observedDisk{}})
	if got := reason("disk"); got != "/ at 92.0% (threshold 90%)" {
		t.Fatal(got)
	}
	observe(now+20, sample{disks: []observedDisk{}})
	if got := reason("disk"); got != "mount gone" {
		t.Fatal(got)
	}
	for i := range int64(31) {
		c.Advance(10 * time.Second)
		observe(now+30+i*10, sample{metricRow: metricRow{cpu: ptr(93.1), load1: ptr(8.2)}})
	}
	if got := reason("cpu"); got != "CPU 93.1% for 5 min (threshold 90%)" {
		t.Fatal(got)
	}
	if got := reason("load"); got != "load 8.2 for 5 min (threshold 8.0 = 2.0 × 4 cores)" {
		t.Fatal(got)
	}
	s.latest = map[string]latestObservation{}
	observe(now+340, sample{metricRow: metricRow{cpu: ptr(10.0)}})
	observe(now+350, sample{metricRow: metricRow{cpu: ptr(10.0)}})
	if got := reason("cpu"); got != "back to normal" {
		t.Fatal(got)
	}
}

func TestS3_CTR_1_S3_CTR_2_S3_CTR_3_S3_CTR_4_S3_CTR_5_S3_CTR_6_S3_ALR_1_ContainerMessages(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	set := func(removed, enabled bool) {
		t.Helper()
		if err := d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE servers SET docker_enabled=?,docker_alert_removed=? WHERE id=?`, enabled, removed, scope.id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	set(false, true)
	send := func(count int, info *dockerState, names ...observedContainer) {
		t.Helper()
		now := c.Now().Unix()
		in := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli()}
		for i := range count {
			in.samples = append(in.samples, sample{metricRow: metricRow{ts: now - 10*int64(count-i-1)}})
		}
		last := &in.samples[len(in.samples)-1]
		last.docker, last.containers = info, names
		writeEvaluationFixture(t, d, s, in)
		c.Advance(10 * time.Second)
	}
	status := func(want int, state, reason string) {
		t.Helper()
		rows, err := readContainers(ctx, d.Reader(), scope)
		if err != nil || len(rows) != want || want != 0 && rows[0].state != state {
			t.Fatal(rows, err)
		}
		if reason == "" {
			return
		}
		var got string
		if err := d.Reader().QueryRowContext(ctx, `SELECT last_reason FROM incidents WHERE source_id='server' AND kind='container_down' ORDER BY id DESC LIMIT 1`).Scan(&got); err != nil || got != reason {
			t.Fatal(got, reason, err)
		}
	}
	ok := &dockerState{State: "ok"}
	web := observedContainer{Name: "web", State: "running"}
	send(5, ok, web)
	status(1, "running", "")
	send(1, &dockerState{State: "ok", Truncated: true})
	status(1, "running", "")
	unavailable := &dockerState{State: "unavailable"}
	send(1, unavailable)
	c.Advance(120 * time.Second)
	send(1, unavailable)
	status(1, "running", "docker unavailable")
	send(1, ok, web)
	send(1, ok, web)
	status(1, "running", "running")
	set(true, true)
	send(1, ok)
	c.Advance(120 * time.Second)
	send(1, ok)
	status(1, "missing", "removed")
	set(false, true)
	send(1, ok)
	status(0, "", "removed")
	for j := range 3 {
		var list []observedContainer
		for i := range 50 {
			list = append(list, observedContainer{Name: fmt.Sprintf("web%03d", j*50+i), State: "running"})
		}
		send(1, &dockerState{State: "ok", Truncated: true}, list...)
	}
	status(100, "running", "")
	set(false, false)
	send(1, nil)
	status(0, "", "")
}

func TestS3_CTR_3_DockerBlipKeepsContainersUp(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE servers SET docker_enabled=1 WHERE id=?`, scope.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	send := func(after time.Duration, info *dockerState, names ...observedContainer) {
		t.Helper()
		c.Advance(after)
		writeEvaluationFixture(t, d, s, &ingestItem{
			session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(),
			samples: []sample{{metricRow: metricRow{ts: c.Now().Unix()}, docker: info, containers: names}},
		})
	}
	down := func(want int) {
		t.Helper()
		view, err := readServerView(ctx, d.Reader(), scope)
		if err != nil || view.down != want {
			t.Fatal(view.down, want, err)
		}
		var open int
		if err := d.Reader().QueryRowContext(ctx, `SELECT count(*) FROM incidents WHERE source_id=? AND kind='container_down' AND state='open'`, scope.id).Scan(&open); err != nil || open != want {
			t.Fatal(open, want, err)
		}
	}
	ok, unavailable := &dockerState{State: "ok"}, &dockerState{State: "unavailable"}
	web := observedContainer{Name: "web", State: "running"}
	send(0, ok, web)
	send(30*time.Second, unavailable)
	down(0)
	send(30*time.Second, ok, web)
	send(30*time.Second, unavailable)
	first := c.Now().UnixMilli()
	send(90*time.Second, unavailable)
	down(0)
	send(30*time.Second, unavailable)
	down(1)
	rows, err := readContainers(ctx, d.Reader(), scope)
	if err != nil || len(rows) != 1 || rows[0].downSinceMS == nil || *rows[0].downSinceMS != first {
		t.Fatal(rows, err)
	}
}

// An agent rolled back to an older version, or one that cannot list its mounts, sends samples without these groups.
func TestS3_THR_9_GroupNoLongerSent(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	send := func(after time.Duration, obs sample) {
		t.Helper()
		c.Advance(after)
		obs.ts, obs.cpu = c.Now().Unix(), ptr(5.0)
		writeEvaluationFixture(t, d, s, &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{obs}})
	}
	want := func(open string, disks, temps int) {
		t.Helper()
		var got string
		if err := d.Reader().QueryRowContext(ctx, `SELECT coalesce(group_concat(kind),'') FROM (SELECT kind FROM incidents WHERE state='open' ORDER BY kind)`).Scan(&got); err != nil || got != open {
			t.Fatalf("open incidents %q, want %q: %v", got, open, err)
		}
		latest, err := s.Latest(ctx, "one", "server")
		if err != nil || len(latest.Disks) != disks || len(latest.Temps) != temps {
			t.Fatalf("latest = %d disks, %d sensors, want %d and %d: %v", len(latest.Disks), len(latest.Temps), disks, temps, err)
		}
	}
	full := sample{
		disks: []observedDisk{{Mount: "/", Used: ptr(int64(95)), Avail: ptr(int64(5)), Total: ptr(int64(100))}},
		temps: []observedTemp{{"CPU", tempCPU, ptr(90.0)}, {"nvme0", tempDisk, ptr(90.0)}},
	}
	fill := func() {
		t.Helper()
		for range 31 {
			send(10*time.Second, full)
		}
		want("cpu_temp,disk,disk_temp", 1, 2)
	}
	// quiet sends samples without either group for ten minutes, the longest time that changes nothing.
	quiet := func() {
		t.Helper()
		for range 20 {
			send(30*time.Second, sample{})
		}
	}
	fill()
	quiet()
	want("cpu_temp,disk,disk_temp", 1, 2)
	send(30*time.Second, sample{})
	want("", 0, 0)

	// Without in-memory state the ten minutes start again.
	fill()
	s.latest = map[string]latestObservation{}
	send(30*time.Second, sample{})
	quiet()
	want("cpu_temp,disk,disk_temp", 0, 0)
	send(30*time.Second, sample{})
	want("", 0, 0)

	// So they do after a pause: its first sample may lie between two disk ticks.
	fill()
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `UPDATE servers SET send_interval_s=300 WHERE id='server'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	send(11*time.Minute, sample{})
	want("cpu_temp,disk,disk_temp", 1, 2)
	quiet()
	want("cpu_temp,disk,disk_temp", 1, 2)
	send(30*time.Second, sample{})
	want("", 0, 0)
}

// containerFixture is a server with Docker monitoring; send stores one live message with its containers after a pause.
func containerFixture(t *testing.T) (*db.DB, func(time.Duration, *dockerState, ...observedContainer), func() (names []string, open string)) {
	t.Helper()
	d, s, session, c := fixtureIngest(t, false)
	ctx, scope := t.Context(), serverScope{"one", "server"}
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE servers SET docker_enabled=1 WHERE id=?`, scope.id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	send := func(after time.Duration, info *dockerState, list ...observedContainer) {
		t.Helper()
		c.Advance(after)
		writeEvaluationFixture(t, d, s, &ingestItem{
			session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(),
			samples: []sample{{metricRow: metricRow{ts: c.Now().Unix()}, docker: info, containers: list}},
		})
	}
	state := func() ([]string, string) {
		t.Helper()
		latest, err := s.Latest(ctx, scope.workspace, scope.id)
		if err != nil {
			t.Fatal(err)
		}
		names := []string{}
		for _, row := range latest.Containers {
			names = append(names, row.Name+" "+row.State)
		}
		view, err := readServerView(ctx, d.Reader(), scope)
		if err != nil || view.running+view.down > len(names) {
			t.Fatalf("%d running and %d down of %v: %v", view.running, view.down, names, err)
		}
		var open string
		if err := d.Reader().QueryRowContext(ctx, `SELECT coalesce(group_concat(detail_id||' '||last_reason),'') FROM incidents
 WHERE source_id=? AND kind='container_down' AND state='open'`, scope.id).Scan(&open); err != nil {
			t.Fatal(err)
		}
		return names, open
	}
	return d, send, state
}

func wantContainers(t *testing.T, state func() ([]string, string), open string, names ...string) {
	t.Helper()
	gotNames, gotOpen := state()
	if gotOpen != open || !slices.Equal(gotNames, names) {
		t.Fatalf("containers %q, open %q; want %q, open %q", gotNames, gotOpen, names, open)
	}
}

func TestS3_CTR_2_CutListKeepsTheDelay(t *testing.T) {
	_, send, state := containerFixture(t)
	cut := &dockerState{State: "ok", Truncated: true}
	web, stopped, other := observedContainer{Name: "web", State: "running"}, observedContainer{Name: "web", State: "exited"}, observedContainer{Name: "db", State: "running"}
	send(0, cut, web, other)
	send(30*time.Second, cut, stopped, other)
	send(30*time.Second, cut, other)
	wantContainers(t, state, "", "db running", "web exited")
	send(90*time.Second, cut, other)
	wantContainers(t, state, "web exited", "db running", "web exited")
	send(30*time.Second, cut, web, other)
	send(30*time.Second, cut, web, other)
	wantContainers(t, state, "", "db running", "web running")
	// Docker did not answer for longer than the delay: a running container behind the limit is up again with it.
	lost := &dockerState{State: "unavailable"}
	send(30*time.Second, lost)
	send(3*time.Minute, lost)
	wantContainers(t, state, "db docker unavailable,web docker unavailable", "db running", "web running")
	send(30*time.Second, cut, web)
	send(30*time.Second, cut, web)
	wantContainers(t, state, "", "db running", "web running")
	// Listed once after such an outage, then behind the limit again.
	send(30*time.Second, lost)
	send(3*time.Minute, lost)
	send(30*time.Second, cut, web, other)
	send(30*time.Second, cut, web)
	send(30*time.Second, cut, web)
	wantContainers(t, state, "", "db running", "web running")
	// The hub first hears of a container when it stops: the agent saw it running.
	send(30*time.Second, cut, web, other, observedContainer{Name: "late", State: "exited", Ran: true}, observedContainer{Name: "job", State: "exited"})
	send(3*time.Minute, cut, web, other)
	wantContainers(t, state, "late exited", "db running", "web running", "job exited", "late exited")
	send(30*time.Second, &dockerState{State: "ok", Truncated: true, gone: []string{"late", "job"}}, web, other)
	wantContainers(t, state, "", "db running", "web running")
	// The agent names what was removed, which a cut list does not show.
	send(30*time.Second, cut, stopped, other)
	send(30*time.Second, &dockerState{State: "ok", Truncated: true, gone: []string{"web"}}, other)
	send(3*time.Minute, cut, other)
	wantContainers(t, state, "", "db running")
	send(30*time.Second, cut, web, other)
	// A container the hub had to leave out of an unreadable list is not gone.
	send(30*time.Second, &dockerState{State: "ok", incomplete: true}, other)
	wantContainers(t, state, "", "db running", "web running")
}

func TestS3_CTR_7_ContainerThatDoesNotComeBack(t *testing.T) {
	d, send, state := containerFixture(t)
	ok := &dockerState{State: "ok"}
	web, failed := observedContainer{Name: "web", State: "running"}, observedContainer{Name: "web", State: "exited"}
	send(0, ok, web)
	send(30*time.Second, ok)
	wantContainers(t, state, "")
	send(23*time.Hour, ok, failed)
	wantContainers(t, state, "", "web exited")
	send(2*time.Minute, ok, failed)
	wantContainers(t, state, "web exited", "web exited")

	// It stopped a day before it went, or has been gone for a day: a new container that never ran.
	send(24*time.Hour, ok, failed)
	send(30*time.Second, ok)
	send(30*time.Second, ok, failed)
	send(2*time.Minute, ok, failed)
	wantContainers(t, state, "", "web exited")
	send(30*time.Second, ok, web)
	send(30*time.Second, ok)
	send(24*time.Hour+time.Second, ok, failed)
	send(2*time.Minute, ok, failed)
	wantContainers(t, state, "", "web exited")

	for i := range maxGone + 5 {
		send(30*time.Second, ok, observedContainer{Name: fmt.Sprintf("job%03d", i), State: "running"})
	}
	send(30*time.Second, ok)
	wantContainers(t, state, "")
	var rows int
	if err := d.Reader().QueryRowContext(t.Context(), `SELECT count(*) FROM server_containers`).Scan(&rows); err != nil || rows != maxGone {
		t.Fatalf("%d remembered containers: %v", rows, err)
	}
}

func TestS3_THR_3_S3_THR_4_OverrideAndRotation(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	observe := func(value float64) {
		t.Helper()
		c.Advance(10 * time.Second)
		in := &ingestItem{
			session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(),
			samples: []sample{{metricRow: metricRow{ts: c.Now().Unix(), cpu: &value}}},
		}
		writeEvaluationFixture(t, d, s, in)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `INSERT INTO alert_rules
(id,workspace_id,name,kind,target_type,target_id,threshold,duration_s,enabled,created,updated)
VALUES ('cpu-override','one','CPU','cpu','server','server',90,0,1,1,1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	observe(99)
	if err := d.Write(ctx, func(tx *db.Tx) error { return s.rotateToken(tx.Context(), tx, scope.id) }); err != nil {
		t.Fatal(err)
	}
	observe(70)
	observe(70)
	var resolved int
	if err := d.Reader().QueryRowContext(ctx, `SELECT count(*) FROM incidents WHERE source_id=? AND kind='cpu' AND state='resolved' AND last_reason='back to normal'`, scope.id).Scan(&resolved); err != nil || resolved != 1 {
		t.Fatal(resolved, err)
	}
	observe(99)
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `UPDATE alert_rules SET enabled=0 WHERE id='cpu-override'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	observe(99)
	observe(99)
	if err := d.Reader().QueryRowContext(ctx, `SELECT count(*) FROM incidents WHERE source_id=? AND kind='cpu' AND state='resolved' AND last_reason='rule disabled'`, scope.id).Scan(&resolved); err != nil || resolved != 1 {
		t.Fatal(resolved, err)
	}
}

func TestS3_THR_6_ClockSetBackStartsTheStateAnew(t *testing.T) {
	d, s, session, c := fixtureIngest(t, false)
	ctx := t.Context()
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `UPDATE servers SET docker_enabled=1, docker_history=1 WHERE id='server'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	observe := func(cpu float64, used int64, state string) {
		t.Helper()
		c.Advance(10 * time.Second)
		writeEvaluationFixture(t, d, s, &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{
			metricRow: metricRow{ts: c.Now().Unix(), cpu: &cpu},
			disks:     []observedDisk{{Mount: "/", Used: ptr(used), Avail: ptr(100 - used), Total: ptr(int64(100))}},
			docker:    &dockerState{State: "ok"}, containers: []observedContainer{{Name: "app", State: state, CPU: ptr(1.5)}},
		}}})
	}
	observe(10, 10, "running")
	// The fake clock cannot go back, so the state moves ahead: this is what the hub holds after the step.
	const ahead = int64(3 * 3600)
	last := s.latest["server"]
	last.sample.ts, last.evaluation.lastTS, last.history.ts = last.sample.ts+ahead, last.evaluation.lastTS+ahead, last.history.ts+ahead
	last.diskTS, last.dockerTS = last.diskTS+ahead, last.dockerTS+ahead
	s.latest["server"] = last
	for range 14 {
		observe(99, 99, "exited")
	}
	var kinds string
	var minutes int
	if err := d.Reader().QueryRowContext(ctx, `SELECT (SELECT coalesce(group_concat(kind), '') FROM (SELECT kind FROM incidents
		WHERE state='open' ORDER BY kind)), (SELECT count(DISTINCT ts) FROM container_metrics_1m)`).Scan(&kinds, &minutes); err != nil {
		t.Fatal(err)
	}
	if kinds != "container_down,disk" || minutes < 3 {
		t.Errorf("open incidents %q, %d minutes of container history", kinds, minutes)
	}
	latest, err := s.Latest(ctx, "one", "server")
	if err != nil {
		t.Fatal(err)
	}
	if last := s.latest["server"]; *last.sample.cpu != 99 || last.containers[0].State != "exited" || latest.ClockSkew != nil {
		t.Errorf("the values from before stay: %+v", last)
	}
}

func TestS3_ING_3_LowDiskStillEvaluatesAlerts(t *testing.T) {
	d, s, session, c := fixtureIngest(t, true)
	ctx := t.Context()
	if err := s.alerts.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), `UPDATE servers SET docker_enabled=1 WHERE id='server'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	disk := []observedDisk{{Mount: "/", Used: ptr(int64(95)), Avail: ptr(int64(5)), Total: ptr(int64(100))}}
	observe := func(cpu float64, disks []observedDisk, state string) *ingestItem {
		t.Helper()
		c.Advance(10 * time.Second)
		in := &ingestItem{session: session, peer: session.peer, receivedMS: c.Now().UnixMilli(), samples: []sample{{
			metricRow: metricRow{ts: c.Now().Unix(), cpu: &cpu}, disks: disks,
			docker: &dockerState{State: "ok"}, containers: []observedContainer{{Name: "app", State: state}},
		}}}
		// The agent sends a message again when it got no answer: the second copy changes nothing.
		writeEvaluationFixture(t, d, s, in)
		writeEvaluationFixture(t, d, s, in)
		return in
	}
	open := func() (kinds string) {
		t.Helper()
		if err := d.Reader().QueryRowContext(ctx, `SELECT coalesce(group_concat(kind), '') FROM
			(SELECT kind FROM incidents WHERE state='open' ORDER BY kind)`).Scan(&kinds); err != nil {
			t.Fatal(err)
		}
		return kinds
	}
	observe(95, disk, "running")
	for range 31 {
		observe(95, disk, "exited")
	}
	if got := open(); got != "container_down,cpu,disk" {
		t.Fatalf("open incidents with a low disk = %q", got)
	}
	disk = []observedDisk{{Mount: "/", Used: ptr(int64(10)), Avail: ptr(int64(90)), Total: ptr(int64(100))}}
	again := observe(5, disk, "running")
	// The third copy comes when the disk has room again: its samples are stored, but the message counted already.
	if err := d.Write(ctx, func(tx *db.Tx) error {
		scope := serverScope{"one", "server"}
		cfg, err := readServer(tx.Context(), tx, scope)
		if err != nil {
			return err
		}
		last := s.latest[scope.id]
		last.evaluation = last.evaluation.clone()
		return s.evaluate(tx.Context(), tx, scope, cfg, &last, again.samples, again.samples[0].ts, again.receivedMS)
	}); err != nil {
		t.Fatal(err)
	}
	if got := open(); got != "container_down,cpu,disk" {
		t.Fatalf("open incidents after copies of one good message = %q", got)
	}
	for range 2 {
		observe(5, disk, "running")
	}
	if got := open(); got != "" {
		t.Fatalf("incidents after the recovery = %q", got)
	}
	rows := 0
	if err := d.Reader().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM metrics_raw)+(SELECT count(*) FROM disk_metrics_1m)`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("stored %d metric rows with a low disk: %v", rows, err)
	}
}

func writeEvaluationFixture(t *testing.T, d *db.DB, s *Service, in *ingestItem) {
	t.Helper()
	if err := d.Write(t.Context(), func(tx *db.Tx) error { return s.write(tx, []*ingestItem{in}) }); err != nil {
		t.Fatal(err)
	}
}
