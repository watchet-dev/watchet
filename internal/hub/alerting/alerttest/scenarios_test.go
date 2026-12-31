package alerttest_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

const botToken = "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefgh"

func newChannel(t *testing.T, c *apptest.Client, base string, isDefault bool) string {
	t.Helper()
	res := c.Do(http.MethodPost, base+"/channels", map[string]any{
		"name": "C", "type": "telegram", "is_default": isDefault, "config": map[string]any{"bot_token": botToken, "chat_id": 1},
	})
	if res.Status() != http.StatusCreated {
		t.Fatalf("channel: %d %s", res.Status(), res.Body())
	}
	var v struct{ ID string }
	res.Decode(&v)
	return v.ID
}

func call(t *testing.T, c *apptest.Client, base, action, src, kind, severity string) {
	t.Helper()
	body := map[string]any{"source_id": src, "name": src, "kind": kind, "severity": severity, "reason": "fixture"}
	if res := c.Do(http.MethodPost, base+"/t-alert/"+action, body); res.Status() != http.StatusOK {
		t.Fatalf("%s %s: %d %s", action, src, res.Status(), res.Body())
	}
}

func n(t *testing.T, h *apptest.Hub, query string, args ...any) int64 {
	t.Helper()
	return h.Read(t, "SELECT count(*) AS n FROM "+query, args...)[0]["n"].(int64)
}

// eventually polls a condition while the background sender works on real time.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// runJob runs a job once; a scheduled run that the fake clock started first is waited out.
func runJob(t *testing.T, h *apptest.Hub, name string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := h.RunJob(name)
		if err == nil {
			return
		}
		if err.Error() != "job already running" || time.Now().After(deadline) {
			t.Fatalf("job %s: %v", name, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestS0_DB_18_S1_ENG_15_S1_MNT_2_LowDiskKeepsAlertingAndFreeing(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource(), apptest.WithTelegram(), apptest.WithFakeNet(true),
		apptest.WithEnv(map[string]string{"WATCHET_MIN_FREE_MB": "1048576", "WATCHET_BACKUP_MIN_FREE_GB": "2000"}))
	s := h.Seed()
	if err := h.RunJob("disk_check"); err == nil {
		t.Skip("more than 1 TiB is free here, so the disk cannot count as low")
	}
	base := "/api/watchet/w/" + s.W.Slug
	newChannel(t, s.Dev, base, true)
	call(t, s.Dev, base, "open", "old", "test_down", "warning")
	h.Exec(t, `UPDATE incidents SET state='resolved', started_ms=1, resolved_ms=1 WHERE source_id='old'`)
	call(t, s.Dev, base, "open", "held", "test_down", "warning")
	h.Exec(t, `UPDATE incidents SET held='opened' WHERE source_id='held'`)
	h.Exec(t, `DELETE FROM notifications_log`)

	runJob(t, h, "alerting_remind")
	if got := n(t, h, "notifications_log WHERE event = 'opened' AND workspace_id = ?", s.W.ID); got != 1 {
		t.Fatalf("held alerts sent with a low disk = %d", got)
	}
	h.AwaitHourlyMetrics(t)
	runJob(t, h, "maintenance_hourly")
	if got := n(t, h, "incidents WHERE source_id = 'old'"); got != 0 {
		t.Fatal("the hourly maintenance freed nothing on a low disk")
	}
}

func TestS1_A4_NetworkLoss(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource(), apptest.WithTelegram(), apptest.WithFakeNet(true))
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	newChannel(t, s.Dev, base, true)
	newChannel(t, s.Adm, "/api/watchet/hub", true)
	call(t, s.Dev, base, "open", "first", "test_down", "warning")
	eventually(t, "the first alert", func() bool { return len(h.Telegram().Requests()) == 1 })

	h.SetOnline(false)
	runJob(t, h, "netcheck")
	call(t, s.Dev, base, "open", "second", "test_down", "warning")
	for range 10 {
		h.Clock().Advance(30 * time.Second)
		for _, job := range []string{"netcheck", "health_probe"} {
			runJob(t, h, job)
		}
	}
	runJob(t, h, "alerting_hub_health")
	if got := n(t, h, "notifications_log WHERE state = 'pending' AND attempts = 0 AND workspace_id = ?", s.W.ID); got != 1 {
		t.Fatalf("pending workspace rows with no attempt = %d", got)
	}
	if got := n(t, h, "notifications_log WHERE state = 'failed'"); got != 0 {
		t.Fatalf("failed rows while offline = %d", got)
	}
	if got := n(t, h, "incidents WHERE kind = 'hub_health' AND state = 'open'"); got != 1 {
		t.Fatalf("open hub_health incidents = %d", got)
	}
	if got := n(t, h, "notifications_log WHERE workspace_id IS NULL AND state = 'pending'"); got != 1 {
		t.Fatalf("pending hub rows = %d", got)
	}
	if got := n(t, h, "incidents WHERE workspace_id = ? AND source_type <> 'test'", s.W.ID); got != 0 {
		t.Fatalf("platform opened %d workspace incidents", got)
	}
	if len(h.Telegram().Requests()) != 1 {
		t.Fatal("a message left the hub while offline")
	}

	h.SetOnline(true)
	runJob(t, h, "netcheck")
	eventually(t, "pending rows after recovery", func() bool { return n(t, h, "notifications_log WHERE state = 'pending'") == 0 })
	runJob(t, h, "health_probe")
	runJob(t, h, "alerting_hub_health")
	if got := n(t, h, "incidents WHERE kind = 'hub_health' AND state = 'resolved'"); got != 1 {
		t.Fatalf("resolved hub_health incidents = %d", got)
	}
}

func TestS1_A5_RuleHandling(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	newChannel(t, s.Dev, base, true)
	other := newChannel(t, s.Dev, base, false)
	h.Exec(t, `INSERT INTO alert_rules (id, workspace_id, name, kind, target_type, created, updated) VALUES
		('global-down', ?, 'test_down', 'test_down', 'test', 0, 0),
		('global-notice', ?, 'test_notice', 'test_notice', 'test', 0, 0)`, s.W.ID, s.W2.ID)

	if res := s.Dev.Do(http.MethodPatch, base+"/alert-rules/global-down", map[string]bool{"enabled": false}); res.Status() != http.StatusOK {
		t.Fatalf("disable: %d", res.Status())
	}
	call(t, s.Dev, base, "open", "quiet", "test_down", "warning")
	if n(t, h, "incidents WHERE source_id = 'quiet'") != 1 || n(t, h, "notifications_log") != 0 {
		t.Fatal("a disabled rule queued a message or lost the incident")
	}

	override := map[string]any{"name": "Loud", "kind": "test_down", "target_type": "test", "target_id": "loud", "repeat_s": 300, "channel_ids": []string{other}}
	if res := s.Dev.Do(http.MethodPost, base+"/alert-rules", override); res.Status() != http.StatusCreated {
		t.Fatalf("override: %d %s", res.Status(), res.Body())
	}
	call(t, s.Dev, base, "open", "loud", "test_down", "warning")
	if n(t, h, "notifications_log WHERE channel_id = ?", other) != 1 || n(t, h, "notifications_log") != 1 {
		t.Fatal("the override did not route to its own channel only")
	}
	// Without a Bot API the message would wait for its retries, and a reminder waits behind it (S1-ENG-15).
	h.Exec(t, "UPDATE notifications_log SET state = 'sent', sent_ms = created, next_attempt_ms = NULL")
	h.Clock().Advance(5*time.Minute + time.Second)
	runJob(t, h, "alerting_remind")
	if n(t, h, "notifications_log WHERE event = 'reminder' AND channel_id = ?", other) != 1 {
		t.Fatal("no reminder after repeat_s")
	}

	until := h.Clock().Now().Add(time.Hour).UnixMilli()
	if res := s.Dev.Do(http.MethodPost, base+"/t-alert/config", map[string]any{"source_id": "muted", "muted_until_ms": until}); res.Status() != http.StatusOK {
		t.Fatalf("mute: %d", res.Status())
	}
	before := n(t, h, "notifications_log")
	call(t, s.Dev, base, "notify", "muted", "test_point", "info")
	if n(t, h, "notifications_log") != before {
		t.Fatal("a muted source queued a message")
	}

	w2 := "/api/watchet/w/" + s.W2.Slug
	call(t, s.Other, w2, "notify", "notice", "test_notice", "info")
	var summary struct {
		Notices []struct{ Kind string } `json:"notices"`
	}
	s.Other.Do(http.MethodGet, w2+"/dashboard/summary", nil).Decode(&summary)
	if len(summary.Notices) != 1 || summary.Notices[0].Kind != "test_notice" {
		t.Fatalf("notices = %+v", summary.Notices)
	}
	res := s.Other.Do(http.MethodPatch, w2+"/alert-rules/global-notice", map[string]bool{"enabled": false})
	if res.Status() != http.StatusConflict || res.Code() != "rule_mandatory" {
		t.Fatalf("disabling a mandatory rule: %d %s", res.Status(), res.Code())
	}
}

func TestS1_A6_Purge(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithTestSource())
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	ch := newChannel(t, s.Dev, base, true)
	override := map[string]any{"name": "R", "kind": "test_down", "target_type": "test", "target_id": "src", "channel_ids": []string{ch}}
	if res := s.Dev.Do(http.MethodPost, base+"/alert-rules", override); res.Status() != http.StatusCreated {
		t.Fatalf("rule: %d", res.Status())
	}
	call(t, s.Dev, base, "open", "src", "test_down", "warning")
	invite := map[string]string{"email": "new@test.local", "role": "observer"}
	if res := s.Dev.Do(http.MethodPost, base+"/invites", invite, apptest.Confirm("invite.create", s.W.ID)); res.Status() != http.StatusCreated {
		t.Fatalf("invite: %d %s", res.Status(), res.Body())
	}
	if res := s.Adm.Do(http.MethodPost, "/api/watchet/workspaces/"+s.W.ID+"/delete", nil, apptest.Confirm("workspace.delete", s.W.ID)); res.Status() != http.StatusOK {
		t.Fatalf("delete: %d", res.Status())
	}
	purgeAt := h.Read(t, "SELECT purge_at FROM workspaces WHERE id = ?", s.W.ID)[0]["purge_at"].(int64)
	// The baseline is read before the clock moves: a scheduled maintenance run may purge right after Advance.
	auditBefore := n(t, h, "audit_log WHERE workspace_id = ?", s.W.ID)
	h.Clock().Advance(time.Duration(purgeAt-h.Clock().Now().UnixMilli())*time.Millisecond + time.Hour)
	h.AwaitHourlyMetrics(t)
	runJob(t, h, "maintenance_hourly")
	for _, table := range []string{"notification_channels", "alert_rules", "incidents", "notifications_log", "workspace_members", "invites"} {
		if got := n(t, h, table+" WHERE workspace_id = ?", s.W.ID); got != 0 {
			t.Errorf("%s keeps %d rows of the purged workspace", table, got)
		}
	}
	if h.Read(t, "SELECT purged_ms FROM workspaces WHERE id = ?", s.W.ID)[0]["purged_ms"] == nil {
		t.Fatal("purged_ms not set")
	}
	if n(t, h, "audit_log WHERE workspace_id = ? AND action = 'workspace.purged'", s.W.ID) != 1 {
		t.Fatal("no workspace.purged audit row")
	}
	if got := n(t, h, "audit_log WHERE workspace_id = ?", s.W.ID); got != auditBefore+1 {
		t.Fatalf("audit rows of the workspace = %d, want %d", got, auditBefore+1)
	}
	res := s.Adm.Do(http.MethodPost, "/api/watchet/workspaces/"+s.W.ID+"/restore", nil, apptest.Confirm("workspace.restore", s.W.ID))
	if res.Status() != http.StatusConflict || res.Code() != "purge_due" {
		t.Fatalf("restore after purge: %d %s", res.Status(), res.Code())
	}
	h.AwaitHourlyMetrics(t)
	runJob(t, h, "maintenance_hourly")
	if n(t, h, "audit_log WHERE action = 'workspace.purged'") != 1 {
		t.Fatal("a second run purged again")
	}
}
