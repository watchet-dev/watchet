package alerting

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

type routeFixture struct {
	routes []string
	mute   time.Time
}

func (r *routeFixture) Channels(context.Context, string) ([]string, error)    { return r.routes, nil }
func (r *routeFixture) MutedUntil(context.Context, string) (time.Time, error) { return r.mute, nil }
func (*routeFixture) Exists(context.Context, db.Querier, string, string) (bool, error) {
	return true, nil
}

func TestS1_DB_3_S1_ENG_10_S1_ENG_11_S1_ENG_12_S1_ENG_13_S1_ENG_14_S1_ENG_15_Delivery(t *testing.T) {
	t.Parallel()
	e, d, c := fixture(t)
	ctx := t.Context()
	resolver := new(routeFixture)
	if err := e.RegisterSource("test", resolver); err != nil {
		t.Fatal(err)
	}
	if err := e.RegisterKind(KindSpec{Name: "test_down", SourceType: "test", Severity: Warning, DefaultOn: true}); err != nil {
		t.Fatal(err)
	}
	write := func(f func(*db.Tx) error) {
		t.Helper()
		if err := d.Write(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	sql := func(query string) {
		t.Helper()
		write(func(tx *db.Tx) error {
			_, err := tx.ExecContext(ctx, query)
			return err
		})
	}
	count := func(query string) int {
		t.Helper()
		var n int
		if err := d.Reader().QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sql(`INSERT INTO workspaces (id, name, slug, created, updated) VALUES
		('one', 'One', 'one', 0, 0), ('two', 'Two', 'two', 0, 0);
		INSERT INTO notification_channels (id, workspace_id, name, type, is_default, config, created, updated) VALUES
		('default', 'one', 'Default', 'telegram', 1, 'fixture', 0, 0),
		('override', 'one', 'Override', 'telegram', 0, 'fixture', 0, 0),
		('foreign', 'two', 'Foreign', 'telegram', 1, 'fixture', 0, 0),
		('hub', NULL, 'Hub', 'telegram', 1, 'fixture', 0, 0)`)
	if err := e.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	sql(`INSERT INTO alert_rules (id, workspace_id, name, kind, target_type, target_id, repeat_s, enabled, created, updated)
			VALUES ('target', 'one', 'Override', 'test_down', 'test', 'service', 300, 0, 0, 0);
		INSERT INTO alert_rule_channels VALUES ('target', 'override'), ('target', 'foreign')`)
	event := Event{WorkspaceID: "one", SourceType: "test", SourceID: "service", Kind: "test_down", Severity: Warning, URL: "/w/one/test"}
	wakes := 0
	e.SetWake(func() { wakes++ })
	write(func(tx *db.Tx) error { return e.Open(ctx, tx, event) })
	if wakes != 0 || count("SELECT count(*) FROM notifications_log") != 0 {
		t.Fatal("disabled target rule fell through")
	}
	sql("UPDATE alert_rules SET enabled = 1 WHERE id = 'target'")
	event.DetailID = "muted"
	resolver.mute = c.Now().Add(time.Minute)
	write(func(tx *db.Tx) error { return e.Open(ctx, tx, event) })
	if wakes != 0 {
		t.Fatal("muted alert woke sender")
	}
	c.Advance(time.Minute)
	event.DetailID = "live"
	rollback := errors.New("rollback")
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := e.Open(ctx, tx, event); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if wakes != 0 || count("SELECT count(*) FROM notifications_log") != 0 {
		t.Fatal("rolled-back open left a delivery or woke the sender")
	}
	write(func(tx *db.Tx) error {
		if err := e.Open(ctx, tx, event); err != nil {
			return err
		}
		if wakes != 0 {
			return errors.New("sender woken before commit")
		}
		return nil
	})
	colliding := event
	colliding.WorkspaceID, colliding.URL = "two", "/w/two/test"
	if err := d.Write(ctx, func(tx *db.Tx) error { return e.Open(ctx, tx, colliding) }); !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("cross-workspace collision: %v", err)
	}
	write(func(tx *db.Tx) error { return e.Resolve(ctx, tx, colliding) })
	if wakes != 1 || count("SELECT count(*) FROM notifications_log WHERE channel_id = 'override'") != 1 {
		t.Fatal("target routes did not select just the local enabled override")
	}
	sql("UPDATE notifications_log SET state = 'sent', sent_ms = created, next_attempt_ms = NULL")
	c.Advance(5 * time.Minute)
	if err := e.remind(ctx); err != nil {
		t.Fatal(err)
	}
	if count("SELECT count(*) FROM notifications_log WHERE event = 'reminder' AND channel_id = 'override'") != 1 {
		t.Fatal("due reminder missing")
	}
	sql("DELETE FROM alert_rule_channels WHERE rule_id = 'target'")
	write(func(tx *db.Tx) error { return e.Resolve(ctx, tx, event) })
	if count("SELECT count(*) FROM notifications_log WHERE state = 'skipped' AND error = 'superseded'") != 1 ||
		count("SELECT count(*) FROM notifications_log WHERE event = 'resolved' AND channel_id = 'override' AND body LIKE '%Lasted%'") != 1 {
		t.Fatal("a pending reminder was not combined into recovery on the original channel")
	}
	sql("UPDATE notification_channels SET enabled = 0 WHERE workspace_id = 'one'")
	point := Event{WorkspaceID: "one", SourceType: "workspace", SourceID: "one", Kind: "workspace_admin_joined", Severity: Info, URL: "/w/one/members"}
	write(func(tx *db.Tx) error { return e.Notify(ctx, tx, point) })
	if count("SELECT count(*) FROM incidents WHERE kind = 'workspace_admin_joined' AND point = 1") != 1 ||
		count("SELECT count(*) FROM notifications_log WHERE event = 'point'") != 0 {
		t.Fatal("mandatory point without enabled channels was not preserved without a delivery")
	}
}

func TestS1_ENG_17_S1_ENG_18_HubHealth(t *testing.T) {
	t.Parallel()
	e, d, c := fixture(t)
	ctx := t.Context()
	setup := func(statement string) {
		t.Helper()
		if err := d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.ExecContext(ctx, statement)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	setup(`INSERT INTO notification_channels (id, name, type, config, created, updated)
		VALUES ('hub-channel', 'Hub', 'telegram', 'fixture', 0, 0)`)
	snapshot := health.Snapshot{DBOK: true, Components: map[string]health.Component{"disk": {Detail: "full"}, "network": {Detail: "offline"}}}
	j := jobs.NewRunner(c, e.log)
	if err := e.RegisterJobs(j, func() health.Snapshot { return snapshot }); err != nil {
		t.Fatal(err)
	}
	j.Start(ctx)
	t.Cleanup(func() {
		if err := j.Stop(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	setup(`CREATE TRIGGER refuse_health BEFORE INSERT ON incidents BEGIN SELECT RAISE(ABORT, 'fixture failure'); END`)
	direct := make(chan Message, 2)
	e.SetNotifierLookup(func(_ context.Context, id string, m Message) error {
		if id != "hub-channel" {
			t.Errorf("direct channel = %s", id)
		}
		direct <- m
		return nil
	})
	for range 2 {
		if err := j.RunNow(ctx, "alerting_hub_health"); err == nil {
			t.Fatal("write failure hidden")
		}
	}
	if len(direct) != 1 || !strings.Contains((<-direct).Body, "Disk space: full\nInternet connection: offline") {
		t.Fatal("direct fallback missing ordered reasons or ignored rate limit")
	}
	setup("DROP TRIGGER refuse_health")
	if err := j.RunNow(ctx, "alerting_hub_health"); err != nil {
		t.Fatal(err)
	}
	snapshot = health.Snapshot{OK: true, DBOK: true}
	if err := j.RunNow(ctx, "alerting_hub_health"); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := d.Reader().QueryRowContext(ctx, `SELECT group_concat(detail_id || ' ' || state) FROM
		(SELECT detail_id, state FROM incidents WHERE kind = 'hub_health' ORDER BY detail_id)`).Scan(&state); err != nil || state != "disk resolved,network resolved" {
		t.Fatalf("hub incident = %q, %v", state, err)
	}
}

func TestS1_ENG_5_SuspendedResolveIsSilent(t *testing.T) {
	t.Parallel()
	e, d, _ := fixture(t)
	ctx := t.Context()
	if err := e.RegisterSource("test", new(routeFixture)); err != nil {
		t.Fatal(err)
	}
	if err := e.RegisterKind(KindSpec{Name: "test_down", SourceType: "test", Severity: Warning, DefaultOn: true}); err != nil {
		t.Fatal(err)
	}
	exec := func(f func(*db.Tx) error) {
		t.Helper()
		if err := d.Write(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	sql := func(query string) {
		t.Helper()
		exec(func(tx *db.Tx) error { _, err := tx.ExecContext(ctx, query); return err })
	}
	count := func(query string) int {
		t.Helper()
		var n int
		if err := d.Reader().QueryRowContext(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sql(`INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('one', 'One', 'one', 0, 0);
		INSERT INTO notification_channels (id, workspace_id, name, type, is_default, config, created, updated)
		VALUES ('default', 'one', 'Default', 'telegram', 1, 'fixture', 0, 0)`)
	if err := e.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	sent := Event{WorkspaceID: "one", SourceType: "test", SourceID: "sent", Kind: "test_down", Severity: Warning, URL: "/w/one/test"}
	pending := sent
	pending.SourceID = "pending"
	exec(func(tx *db.Tx) error { return e.Open(ctx, tx, sent) })
	sql("UPDATE notifications_log SET state = 'sent', sent_ms = created, next_attempt_ms = NULL")
	exec(func(tx *db.Tx) error { return e.Open(ctx, tx, pending) })
	if count("SELECT count(*) FROM notifications_log WHERE event = 'opened'") != 2 {
		t.Fatal("opening messages were not queued")
	}
	sql("UPDATE workspaces SET status = 'suspended' WHERE id = 'one'")
	exec(func(tx *db.Tx) error { return e.Resolve(ctx, tx, sent) })
	exec(func(tx *db.Tx) error { return e.ResolveAll(ctx, tx, "test", "pending", "paused") })
	if n := count("SELECT count(*) FROM incidents WHERE state = 'resolved'"); n != 2 {
		t.Fatalf("suspended workspace left %d of 2 incidents open", 2-n)
	}
	if count("SELECT count(*) FROM notifications_log WHERE event = 'resolved'") != 0 ||
		count("SELECT count(*) FROM notifications_log WHERE state = 'pending'") != 0 {
		t.Fatal("suspended resolve queued or kept a delivery")
	}
}

func TestS9_MSG_1_RenderedPerChannel(t *testing.T) {
	t.Parallel()
	e, d, c := fixture(t)
	ctx := t.Context()
	if err := e.RegisterSource("site", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.RegisterKind(KindSpec{Name: "site_down", SourceType: "site", Severity: Critical, DefaultOn: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('one', 'Client A', 'one', 0, 0);
			INSERT INTO notification_channels (id, workspace_id, name, type, config, lang, tz, created, updated) VALUES
			('ru', 'one', 'Ru', 'telegram', 'fixture', 'ru', 'Europe/Moscow', 0, 0),
			('en', 'one', 'En', 'telegram', 'fixture', 'en', 'UTC', 0, 0)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	c.Set(time.Date(2026, 12, 16, 11, 5, 0, 0, time.UTC))
	event := Event{
		WorkspaceID: "one", SourceType: "site", SourceID: "s1", SourceName: "example.com", Kind: "site_down",
		Severity: Critical, Reason: "status 502", URL: "/w/one/sites/s1",
	}
	if err := d.Write(ctx, func(tx *db.Tx) error { return e.Open(ctx, tx, event) }); err != nil {
		t.Fatal(err)
	}
	c.Advance(7 * time.Minute)
	event.Reason = "recovered"
	if err := d.Write(ctx, func(tx *db.Tx) error { return e.Resolve(ctx, tx, event) }); err != nil {
		t.Fatal(err)
	}
	want := map[string]Message{
		"ru opened":   {Title: "example.com не отвечает", Body: "Пространство: Client A\nПричина: HTTP 502\nС 14:05", Lang: "ru"},
		"en opened":   {Title: "example.com is down", Body: "Workspace: Client A\nReason: HTTP 502\nSince 11:05", Lang: "en"},
		"ru resolved": {Title: "example.com снова работает", Body: "Пространство: Client A\nНе работал 14:05–14:12 (7 мин)", Lang: "ru"},
		"en resolved": {Title: "example.com is up again", Body: "Workspace: Client A\nWas down 11:05–11:12 (7 min)", Lang: "en"},
	}
	rows, err := d.Reader().QueryContext(ctx, "SELECT channel_id, event, title, body FROM notifications_log")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var channel, event, title, body string
		if err := rows.Scan(&channel, &event, &title, &body); err != nil {
			t.Fatal(err)
		}
		var m Message
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			t.Fatal(err)
		}
		w := want[channel+" "+event]
		if title != w.Title || m.Title != w.Title || m.Body != w.Body || m.Lang != w.Lang || m.URL != "https://hub.test/w/one/sites/s1" {
			t.Errorf("%s %s: title %q, message %+v", channel, event, title, m)
		}
		seen++
	}
	if rows.Err() != nil || seen != len(want) {
		t.Fatalf("rows = %d, %v", seen, rows.Err())
	}
}
