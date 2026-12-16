package api_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/proto"
)

type repoFailure struct {
	ID         string `json:"id"`
	Error      string `json:"last_maintenance_error"`
	Log        string `json:"last_maintenance_log"`
	AlertsOpen bool   `json:"maintenance_alerts_open"`
}

func TestS5_MAI_4_S5_MAI_6_S5_API_12_MaintenanceFailureAndManualResolve(t *testing.T) {
	f := newBackupFixture(t)
	agent := f.h.WireAgent(t, f.credential)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := agent.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.h.Clock()), Type: "hello", TS: f.h.Clock().Now().Unix(),
		Data: []byte(`{"agent_version":"1.2.3","protocol":{"min":1,"max":2},"host":{"hostname":"test","tz":"UTC"},"capabilities":["backup"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	if msg, err := agent.Receive(ctx); err != nil || msg.Type != "welcome" {
		t.Fatalf("agent welcome: %s %v", msg.Type, err)
	}
	var command string
	issued := assertStatus(t, f.seed.Dev.Do("POST", f.base+"/repos/repo/maintain", nil), 202, "")
	var accepted struct {
		CommandID string `json:"command_id"`
	}
	issued.Decode(&accepted)
	for command == "" {
		frame, err := agent.Receive(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if frame.Type == "command" && frame.ID == accepted.CommandID {
			command = frame.ID
		}
	}
	result := `{"name":"backup.maintain","ok":true,"started_at":1,"finished_at":2,"result":{"ok":false,` +
		`"check_ok":false,"error":"check: restic exited with code 1","check_error":"restic exited with code 1",` +
		`"log_tail":"Fatal: pack 0f3a is damaged"},"error":null}`
	if err := agent.Send(ctx, proto.Envelope{
		V: 1, ID: db.NewID(f.h.Clock()), Re: &command, Type: "command_result", Data: []byte(result),
		TS: f.h.Clock().Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	for f.h.Read(t, "SELECT count(*) n FROM incidents WHERE source_id='repo' AND state='open'")[0]["n"] != int64(2) {
		if ctx.Err() != nil {
			t.Fatal("the failed maintenance opened no alerts")
		}
		time.Sleep(10 * time.Millisecond)
	}
	reasons := f.h.Read(t, "SELECT kind,last_reason FROM incidents WHERE source_id='repo' ORDER BY kind")
	if !strings.HasSuffix(reasons[0]["last_reason"].(string), ": restic exited with code 1") ||
		!strings.HasSuffix(reasons[1]["last_reason"].(string), ": check: restic exited with code 1") {
		t.Fatalf("alert reasons carry no agent error: %v", reasons)
	}

	repo := func() repoFailure {
		t.Helper()
		var page struct{ Items []repoFailure }
		assertStatus(t, f.seed.Obs.Do("GET", f.base+"/repos", nil), 200, "").Decode(&page)
		for _, item := range page.Items {
			if item.ID == "repo" {
				return item
			}
		}
		t.Fatal("repository missing from the list")
		return repoFailure{}
	}
	if got := repo(); got.Error != "check: restic exited with code 1" || got.Log != "Fatal: pack 0f3a is damaged" || !got.AlertsOpen {
		t.Fatalf("repository view: %+v", got)
	}

	resolve := f.base + "/repos/repo/resolve-alerts"
	assertStatus(t, f.seed.Obs.Do("POST", resolve, nil), 403, "forbidden")
	assertStatus(t, f.seed.Dev.Do("POST", resolve, nil), 403, "confirm_required")
	assertStatus(t, f.seed.Dev.Do("POST", f.base+"/repos/foreign/resolve-alerts", nil,
		apptest.Confirm("backup.resolve_alerts", "foreign")), 404, "")
	for range 2 {
		var view repoFailure
		assertStatus(t, f.seed.Dev.Do("POST", resolve, nil, apptest.Confirm("backup.resolve_alerts", "repo")), 200, "").Decode(&view)
		if view.AlertsOpen || view.Error == "" {
			t.Fatalf("resolve response: %+v", view)
		}
	}
	closed := f.h.Read(t, "SELECT state,last_reason FROM incidents WHERE source_id='repo'")
	for _, row := range closed {
		if row["state"] != "resolved" || !strings.Contains(row["last_reason"].(string), "closed by hand") {
			t.Fatalf("alerts after resolve: %v", closed)
		}
	}
	audit := f.h.Read(t, "SELECT meta FROM audit_log WHERE action='backup_repo.resolve_alerts'")
	if len(audit) != 1 || !strings.Contains(audit[0]["meta"].(string), "backup_check_failed") {
		t.Fatalf("resolve audit: %v", audit)
	}
}
