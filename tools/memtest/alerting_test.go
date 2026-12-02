//go:build memtest

package memtest

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/test/hubtest"
)

// seedAlerting fills a stopped hub's database with the S1-PERF-1 profile: 3 workspaces, 10 channels,
// 200 open and 10 000 resolved incidents, 20 000 deliveries.
func seedAlerting(t *testing.T, dir string) {
	t.Helper()
	ctx := t.Context()
	d, err := db.Open(ctx, db.Options{Path: filepath.Join(dir, "watchet.db"), Clock: clock.Real()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	}()
	now := time.Now().UnixMilli()
	statements := []string{
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10200)
		INSERT INTO incidents (id, workspace_id, source_type, source_id, source_name, kind, severity, state, dedupe_key,
			last_reason, url, started_ms, resolved_ms, last_seen_ms, created, updated)
		SELECT 'perf-inc-' || i, 'perf-w' || (i % 3 + 1), 'site', 'site-' || i, 'Site ' || i, 'site_down', 'warning',
			CASE WHEN i <= 200 THEN 'open' ELSE 'resolved' END, 'site:site-' || i || '::site_down',
			'HTTP 503 from the probe', '/w/perf/sites/' || i, ?1 - i * 1000,
			CASE WHEN i <= 200 THEN NULL ELSE ?1 - i * 500 END, ?1, ?1, ?1 FROM n`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20000)
		INSERT INTO notifications_log (id, workspace_id, incident_id, channel_id, event, state, attempts, sent_ms,
			title, body, created, updated)
		SELECT 'perf-log-' || i, 'perf-w' || (i % 3 + 1), 'perf-inc-' || (i % 10200 + 1), 'perf-ch-' || (i % 10 + 1),
			'opened', 'sent', 1, ?1, 'Site ' || i || ' opened', '{"event":"opened","title":"Site down"}', ?1 - i * 100, ?1
		FROM n`,
	}
	keys, err := secrets.Load(dir, "", "", "", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if err := keys.RegisterField("notification_channels", "config"); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO workspaces (id, name, slug, status, created, updated) VALUES
			('perf-w1', 'Perf 1', 'perf-one', 'active', 0, 0), ('perf-w2', 'Perf 2', 'perf-two', 'active', 0, 0),
			('perf-w3', 'Perf 3', 'perf-three', 'active', 0, 0)`)
		if err != nil {
			return err
		}
		for i := 1; i <= 10; i++ {
			id := fmt.Sprintf("perf-ch-%d", i)
			sealed, err := keys.Seal("notification_channels", "config", id, []byte(`{"bot_token":"123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefgh","chat_id":1}`))
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated)
				VALUES (?, ?, ?, 'telegram', ?, 0, 0)`, id, fmt.Sprintf("perf-w%d", i%3+1), "Channel "+id, sealed); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range statements {
		if err := d.Write(ctx, func(tx *db.Tx) error {
			_, err := tx.ExecContext(ctx, statement, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestS1_PERF_1_AlertingIdle(t *testing.T) {
	t.Parallel()
	h := hubtest.New(t, "watchet")
	h.StartReady(3 * time.Second)
	h.CreateAdmin(h.Client())
	h.Stop()
	seedAlerting(t, h.Dir)
	h.Start()
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(h.Logs())
		}
	})
	h.PollHealth(5*time.Second, 200)
	c := h.Client()
	h.Login(c, hubtest.Email, hubtest.Password).Want(t, 200, "")
	h, rss := idle(t, h, c)
	t.Logf("%s idle RSS with the alerting profile %d bytes", runtime.GOARCH, rss)
	if rss > 60*mb {
		t.Fatalf("idle RSS %d exceeds %d", rss, 60*mb)
	}
	h.Stop()
}
