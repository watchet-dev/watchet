package access_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/app"
	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type matrixProbes struct {
	router *httpx.Router
	app    *app.App
}

func (*matrixProbes) Name() string { return "matrix_probes" }
func (m *matrixProbes) Register(a *app.App, r *httpx.Router) error {
	m.router = r
	m.app = a
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /t-member", access.Member, matrixOK)
	ws.Handle("POST /t-dev", access.Developer, matrixOK)
	if err := a.Alerting.RegisterSource("matrix", matrixSource{}); err != nil {
		return err
	}
	if err := a.Alerting.RegisterKind(alerting.KindSpec{Name: "matrix_down", SourceType: "matrix", Severity: alerting.Warning, DefaultOn: true}); err != nil {
		return err
	}
	return a.Alerting.RegisterKind(alerting.KindSpec{Name: "matrix_hub", SourceType: "hub", Severity: alerting.Warning, HubLevel: true})
}

// matrixSource accepts every target so that rule creation can succeed for the allowed actor.
type matrixSource struct{}

func (matrixSource) Channels(context.Context, string) ([]string, error)    { return nil, nil }
func (matrixSource) MutedUntil(context.Context, string) (time.Time, error) { return time.Time{}, nil }

func (matrixSource) Exists(context.Context, db.Querier, string, string) (bool, error) {
	return true, nil
}
func (*matrixProbes) Start(context.Context) error           { return nil }
func (*matrixProbes) Stop(context.Context) error            { return nil }
func matrixOK(w http.ResponseWriter, _ *http.Request) error { return httpx.JSON(w, 200, struct{}{}) }

func TestS0_MEM_4_ExplicitMembershipRoutes(t *testing.T) {
	probes := new(matrixProbes)
	_ = apptest.New(t, apptest.WithModules(probes))
	want := map[string]bool{
		"GET /api/watchet/w/{ws}/members":             true,
		"PATCH /api/watchet/w/{ws}/members/{userId}":  true,
		"DELETE /api/watchet/w/{ws}/members/{userId}": true,
		"POST /api/watchet/w/{ws}/members/self":       true,
	}
	for _, route := range probes.router.Routes() {
		if !strings.Contains(route.Pattern, "/members") {
			continue
		}
		key := route.Pattern
		if !want[key] {
			t.Errorf("unexpected membership route %s", route.Pattern)
		}
		delete(want, key)
	}
	for route := range want {
		t.Errorf("missing membership route %s", route)
	}
}

const (
	matrixAPI      = "/api/watchet"
	targetKeyRoute = "POST /api/watchet/w/{ws}/backups/target/key"
	// The current storage of the fixture is a bucket, and its address is refused.
	targetLoginRoute   = "POST /api/watchet/w/{ws}/backups/target/login"
	targetHostKeyRoute = "POST /api/watchet/w/{ws}/backups/target/host-key"
)

type matrixRow struct {
	pattern string
	expect  [6]int
	action  string
}

var (
	publicRow  = [6]int{200, 200, 200, 200, 200, 200}
	sessionRow = [6]int{401, 200, 200, 200, 200, 401}
	adminRow   = [6]int{401, 403, 403, 403, 200, 401}
	memberRow  = [6]int{401, 404, 200, 200, 200, 401}
	// Stage 1 workspace alerting routes use the Member and Developer policies: a hub admin who is not a member
	// gets 403.
	wsReadRow    = [6]int{401, 404, 200, 200, 403, 401}
	sentryRow    = [6]int{401, 401, 401, 401, 401, 401}
	resticRow    = [6]int{401, 401, 401, 401, 401, 403}
	agentSelfRow = [6]int{401, 401, 401, 401, 401, 200}
)

func wsWriteRow(status int) [6]int { return [6]int{401, 404, 403, status, 403, 401} }
func hubRow(status int) [6]int     { return [6]int{401, 403, 403, 403, status, 401} }

var matrix = []matrixRow{
	{"GET /api/watchet/health", publicRow, ""},
	{"POST /api/watchet/auth/login", publicRow, ""},
	{"POST /api/watchet/auth/logout", [6]int{401, 204, 204, 204, 204, 401}, ""},
	{"POST /api/watchet/auth/logout-all", [6]int{401, 204, 204, 204, 204, 401}, ""},
	{"GET /api/watchet/auth/sessions", sessionRow, ""},
	{"DELETE /api/watchet/auth/sessions/{id}", [6]int{401, 204, 204, 204, 204, 401}, ""},
	{"POST /api/watchet/auth/confirm", sessionRow, ""},
	{"GET /api/watchet/me", sessionRow, ""},
	{"PATCH /api/watchet/account", sessionRow, ""},
	{"POST /api/watchet/account/password", [6]int{401, 204, 204, 204, 204, 401}, ""},
	// Stage 18: two-factor sign-in. Without a ticket the code step is refused for everyone; without a setup or with
	// TOTP off the enrolment routes answer 409.
	{"POST /api/watchet/auth/login/totp", [6]int{400, 400, 400, 400, 400, 400}, ""},
	{"GET /api/watchet/account/totp", sessionRow, ""},
	{"POST /api/watchet/account/totp/setup", sessionRow, ""},
	{"POST /api/watchet/account/totp/enable", [6]int{401, 409, 409, 409, 409, 401}, ""},
	{"POST /api/watchet/account/totp/disable", [6]int{401, 409, 409, 409, 409, 401}, ""},
	{"POST /api/watchet/account/totp/recovery-codes", [6]int{401, 409, 409, 409, 409, 401}, ""},
	{"DELETE /api/watchet/users/{id}/totp", hubRow(204), "user.totp_reset"},
	// Stage 26: anyone lists and revokes their own API tokens; the ones of a workspace belong to its owner. The fixture has
	// no token, so a revocation finds none, and the body of a creation is refused before its confirmation.
	{"GET /api/watchet/account/tokens", sessionRow, ""},
	{"POST /api/watchet/account/tokens", [6]int{401, 400, 400, 400, 400, 401}, ""},
	{"DELETE /api/watchet/account/tokens/{id}", [6]int{401, 404, 404, 404, 404, 401}, ""},
	{"GET /api/watchet/w/{ws}/tokens", [6]int{401, 404, 403, 403, 403, 401}, ""},
	{"DELETE /api/watchet/w/{ws}/tokens/{id}", [6]int{401, 404, 403, 403, 403, 401}, ""},
	// Stage 27: only an API token enters, no session.
	{"POST /api/watchet/mcp", sentryRow, ""},
	{"PATCH /api/watchet/w/{ws}/settings", [6]int{401, 404, 403, 403, 403, 401}, ""},
	{"GET /api/watchet/settings", adminRow, ""},
	{"PATCH /api/watchet/settings", adminRow, "settings.urls"},
	{"GET /api/watchet/workspaces", sessionRow, ""},
	{"POST /api/watchet/workspaces", [6]int{401, 403, 403, 403, 201, 401}, ""},
	{"PATCH /api/watchet/workspaces/{id}", adminRow, ""},
	{"POST /api/watchet/workspaces/{id}/suspend", adminRow, "workspace.suspend"},
	{"POST /api/watchet/workspaces/{id}/resume", adminRow, "workspace.resume"},
	{"POST /api/watchet/workspaces/{id}/delete", adminRow, "workspace.delete"},
	{"POST /api/watchet/workspaces/{id}/restore", adminRow, "workspace.restore"},
	{"GET /api/watchet/w/{ws}/members", memberRow, ""},
	// Stage 6: member and invite routes need a permission key; a hub admin who is not a member gets 403 (D-5).
	{"PATCH /api/watchet/w/{ws}/members/{userId}", wsWriteRow(200), "member.update"},
	{"DELETE /api/watchet/w/{ws}/members/{userId}", wsWriteRow(204), "member.remove"},
	{"POST /api/watchet/w/{ws}/members/self", [6]int{401, 404, 403, 403, 200, 401}, "member.self"},
	{"POST /api/watchet/w/{ws}/owner", [6]int{401, 404, 403, 403, 403, 401}, ""},
	{"GET /api/watchet/w/{ws}/invites", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/invites", wsWriteRow(201), "invite.create"},
	{"DELETE /api/watchet/w/{ws}/invites/{id}", wsWriteRow(204), ""},
	{"GET /api/watchet/workspace-invites", adminRow, ""},
	{"POST /api/watchet/workspace-invites", hubRow(201), "workspace_invite.create"},
	{"DELETE /api/watchet/workspace-invites/{id}", hubRow(204), ""},
	{"POST /api/watchet/workspaces/{id}/owner", hubRow(200), "workspace.owner"},
	{"POST /api/watchet/workspaces/{id}/ownership-invite", hubRow(201), "ownership_invite.create"},
	{"POST /api/watchet/join/view", [6]int{200, 0, 0, 0, 0, 200}, ""},
	{"POST /api/watchet/join/accept", [6]int{201, 0, 0, 0, 0, 201}, ""},
	{"GET /api/watchet/w/{ws}/audit", memberRow, ""},
	{"GET /api/watchet/audit", adminRow, ""},
	{"GET /api/watchet/users", adminRow, ""},
	{"PATCH /api/watchet/users/{id}", adminRow, "user.status"},
	{"GET /api/watchet/self-backups", adminRow, ""},
	{"POST /api/watchet/self-backups", [6]int{401, 403, 403, 403, 201, 401}, ""},
	{"GET /api/watchet/system", adminRow, ""},
	{"GET /api/watchet/workspaces/{id}/limits", adminRow, ""},
	{"PATCH /api/watchet/workspaces/{id}/limits", adminRow, "workspace.limits"},
	{"GET /api/watchet/hub/netcheck", adminRow, ""},
	{"GET /api/watchet/w/{ws}/channels", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/channels", wsWriteRow(201), ""},
	{"GET /api/watchet/w/{ws}/channels/{id}", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/channels/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/channels/{id}", wsWriteRow(204), ""},
	{"POST /api/watchet/w/{ws}/channels/{id}/test", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/alert-rules", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/alert-rules", wsWriteRow(201), ""},
	{"GET /api/watchet/w/{ws}/alert-rules/{id}", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/alert-rules/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/alert-rules/{id}", wsWriteRow(204), ""},
	{"GET /api/watchet/w/{ws}/incidents", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/incidents/{id}", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/incidents/{id}/ack", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/notifications", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/dashboard/summary", wsReadRow, ""},
	{"GET /api/watchet/hub/channels", adminRow, ""},
	{"POST /api/watchet/hub/channels", hubRow(201), ""},
	{"GET /api/watchet/hub/channels/{id}", adminRow, ""},
	{"PATCH /api/watchet/hub/channels/{id}", adminRow, ""},
	{"DELETE /api/watchet/hub/channels/{id}", hubRow(204), ""},
	{"POST /api/watchet/hub/channels/{id}/test", adminRow, ""},
	{"GET /api/watchet/hub/alert-rules", adminRow, ""},
	{"POST /api/watchet/hub/alert-rules", hubRow(201), ""},
	{"GET /api/watchet/hub/alert-rules/{id}", adminRow, ""},
	{"PATCH /api/watchet/hub/alert-rules/{id}", adminRow, ""},
	{"DELETE /api/watchet/hub/alert-rules/{id}", hubRow(204), ""},
	{"GET /api/watchet/hub/incidents", adminRow, ""},
	{"GET /api/watchet/hub/incidents/{id}", adminRow, ""},
	{"POST /api/watchet/hub/incidents/{id}/ack", adminRow, ""},
	{"GET /api/watchet/hub/notifications", adminRow, ""},
	// Stage 9: the hub's Telegram bot. Without a bot a link cannot be created (409).
	{"GET /api/watchet/hub/telegram-bot", adminRow, ""},
	{"PUT /api/watchet/hub/telegram-bot", hubRow(200), "telegram_bot.update"},
	{"DELETE /api/watchet/hub/telegram-bot", hubRow(204), "telegram_bot.delete"},
	{"GET /api/watchet/telegram-bot", sessionRow, ""},
	{"GET /api/watchet/hub/smtp", adminRow, ""},
	{"PUT /api/watchet/hub/smtp", hubRow(200), "smtp.update"},
	{"DELETE /api/watchet/hub/smtp", hubRow(204), "smtp.delete"},
	{"POST /api/watchet/hub/smtp/test", hubRow(400), ""},
	{"GET /api/watchet/smtp", sessionRow, ""},
	{"POST /api/watchet/w/{ws}/telegram-links", wsWriteRow(409), ""},
	{"GET /api/watchet/w/{ws}/telegram-links/{id}", wsWriteRow(200), ""},
	{"POST /api/watchet/hub/telegram-links", hubRow(409), ""},
	{"GET /api/watchet/hub/telegram-links/{id}", adminRow, ""},
	{"GET /api/watchet/w/{ws}/servers", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/servers/live", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/servers/sparklines", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/servers/{id}/latest", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/servers/{id}/metrics", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/servers/{id}/metrics/disks", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/servers/{id}/metrics/temperatures", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/servers/{id}/metrics/fans", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/servers/{id}/metrics/containers", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/servers", wsWriteRow(201), ""},
	{"POST /api/watchet/w/{ws}/servers/bulk", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/servers/{id}", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/servers/{id}", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/servers/{id}/rotate-token", wsWriteRow(200), "server.rotate_token"},
	{"DELETE /api/watchet/w/{ws}/servers/{id}", wsWriteRow(204), "server.delete"},
	{"GET /api/watchet/w/{ws}/servers/{id}/commands", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/servers/{id}/commands", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/sites", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/sites", wsWriteRow(201), ""},
	{"POST /api/watchet/w/{ws}/sites/bulk", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/sites/{id}", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/sites/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/sites/{id}", wsWriteRow(204), ""},
	{"POST /api/watchet/w/{ws}/sites/{id}/pause", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/sites/{id}/resume", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/sites/{id}/check-now", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/sites/test", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/sites/dns-records", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/sites/{id}/checks", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/sites/{id}/uptime", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/sites/uptime", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/sites/{id}/latency", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/sites/sparklines", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/ssl", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/ssl", wsWriteRow(201), ""},
	{"POST /api/watchet/w/{ws}/ssl/bulk", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/ssl/{id}", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/ssl/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/ssl/{id}", wsWriteRow(204), ""},
	{"POST /api/watchet/w/{ws}/ssl/{id}/check-now", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/heartbeats", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/heartbeats", wsWriteRow(201), ""},
	{"POST /api/watchet/w/{ws}/heartbeats/bulk", wsWriteRow(200), ""},
	// Stage 17: groups are listed to members and managed with groups.manage.
	{"GET /api/watchet/w/{ws}/groups", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/groups", wsWriteRow(201), ""},
	{"PATCH /api/watchet/w/{ws}/groups/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/groups/{id}", wsWriteRow(204), ""},
	// Stage 20: windows are listed to members and managed with maintenance.manage.
	{"GET /api/watchet/w/{ws}/maintenance", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/maintenance/history", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/maintenance", wsWriteRow(201), ""},
	{"POST /api/watchet/w/{ws}/maintenance/start", wsWriteRow(201), ""},
	{"PATCH /api/watchet/w/{ws}/maintenance/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/maintenance/{id}", wsWriteRow(204), ""},
	{"POST /api/watchet/w/{ws}/maintenance/runs/{id}/end", wsWriteRow(200), ""},
	// Stage 21: pages and incident messages are listed to members and managed with status.manage; a page that is on is public.
	// The hub reads the pages at its start, so the row the test adds is unknown to it.
	{"GET /api/watchet/status/{code}", [6]int{404, 404, 404, 404, 404, 404}, ""},
	{"GET /api/watchet/w/{ws}/status-pages", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/status-pages", wsWriteRow(201), ""},
	{"PATCH /api/watchet/w/{ws}/status-pages/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/status-pages/{id}", wsWriteRow(204), ""},
	{"GET /api/watchet/w/{ws}/reports/sla", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/reports/sla.csv", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/reports/send", wsWriteRow(204), ""},
	{"GET /api/watchet/w/{ws}/report-schedules", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/report-schedules", wsWriteRow(201), ""},
	{"PATCH /api/watchet/w/{ws}/report-schedules/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/report-schedules/{id}", wsWriteRow(204), ""},
	{"POST /api/watchet/w/{ws}/report-schedules/{id}/send", wsWriteRow(204), ""},
	{"GET /api/watchet/w/{ws}/incidents/{id}/messages", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/incidents/{id}/messages", wsWriteRow(201), ""},
	{"DELETE /api/watchet/w/{ws}/incidents/{id}/messages/{message}", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/heartbeats/{id}", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/heartbeats/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/heartbeats/{id}", wsWriteRow(204), ""},
	{"POST /api/watchet/w/{ws}/heartbeats/{id}/pause", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/heartbeats/{id}/resume", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/heartbeats/{id}/regenerate", wsWriteRow(200), "heartbeat.regenerate"},
	{"GET /api/watchet/w/{ws}/heartbeats/{id}/pings", wsReadRow, ""},
	{"GET /ping/{token}", publicRow, ""},
	{"POST /ping/{token}", publicRow, ""},
	{"GET /ping/{token}/start", publicRow, ""},
	{"POST /ping/{token}/start", publicRow, ""},
	{"GET /ping/{token}/fail", publicRow, ""},
	{"POST /ping/{token}/fail", publicRow, ""},
	{"GET /ping/{token}/{rest...}", [6]int{404, 404, 404, 404, 404, 404}, ""},
	{"POST /ping/{token}/{rest...}", [6]int{404, 404, 404, 404, 404, 404}, ""},
	{"POST /api/{pid}/envelope", sentryRow, ""},
	{"POST /api/{pid}/envelope/{$}", sentryRow, ""},
	{"POST /api/{pid}/store", sentryRow, ""},
	{"POST /api/{pid}/store/{$}", sentryRow, ""},
	{"POST /api/{pid}/security", sentryRow, ""},
	{"POST /api/{pid}/security/{$}", sentryRow, ""},
	{"GET /api/watchet/w/{ws}/errors/projects", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/errors/projects", wsWriteRow(201), ""},
	{"GET /api/watchet/w/{ws}/errors/projects/{id}", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/errors/projects/histogram", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/errors/projects/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/errors/projects/{id}", wsWriteRow(204), "errors.delete"},
	{"POST /api/watchet/w/{ws}/errors/projects/{id}/rotate-key", wsWriteRow(200), "errors.rotate_key"},
	{"POST /api/watchet/w/{ws}/errors/projects/{id}/test-event", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/errors/issues", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/errors/releases", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/errors/issues/{id}", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/errors/issues/{id}", wsWriteRow(200), ""},
	{"DELETE /api/watchet/w/{ws}/errors/issues/{id}", wsWriteRow(204), ""},
	{"POST /api/watchet/w/{ws}/errors/issues/bulk", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/errors/issues/{id}/events", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/errors/issues/{id}/events/{eventId}", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/errors/issues/{id}/histogram", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/backups/sources", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/backups/jobs", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/backups/jobs/{id}", wsReadRow, ""},
	{"PATCH /api/watchet/w/{ws}/backups/jobs/{id}", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/backups/jobs/{id}/cancel-pending", wsWriteRow(200), ""},
	{"GET /api/watchet/w/{ws}/backups/jobs/{id}/runs", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/backups/runs", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/backups/jobs/{id}/snapshots", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/backups/jobs/{id}/run", wsWriteRow(202), ""},
	{"GET /api/watchet/w/{ws}/backups/repos", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/backups/repos/{id}/maintain", wsWriteRow(202), ""},
	{"POST /api/watchet/w/{ws}/backups/repos/{id}/allow-large-cleanup", wsWriteRow(200), "backup.allow_large_cleanup"},
	{"POST /api/watchet/w/{ws}/backups/repos/{id}/resolve-alerts", wsWriteRow(200), "backup.resolve_alerts"},
	{"POST /api/watchet/w/{ws}/backups/repos/{id}/read-token", wsWriteRow(201), "backup.read_access"},
	{"GET /api/watchet/w/{ws}/backups/repos/{id}/snapshots", wsReadRow, ""},
	{"GET /api/watchet/w/{ws}/backups/storage", wsReadRow, ""},
	{"GET /api/watchet/hub/backups/storage", adminRow, ""},
	{"GET /api/watchet/w/{ws}/backups/target", wsReadRow, ""},
	{"POST /api/watchet/w/{ws}/backups/target", wsWriteRow(201), "backup.target_propose"},
	// The hub never connects to the loopback address of the seeded bucket: an allowed caller gets as far as the probe,
	// and a failed probe leaves the confirm token unused.
	{targetKeyRoute, wsWriteRow(422), "backup.target_key"},
	{targetLoginRoute, wsWriteRow(409), "backup.target_key"},
	{targetHostKeyRoute, wsWriteRow(422), ""},
	{"POST /api/watchet/w/{ws}/backups/target/ssh-key", wsWriteRow(200), ""},
	{"POST /api/watchet/w/{ws}/backups/target/cancel", wsWriteRow(200), ""},
	{"GET /api/watchet/hub/backups/targets", adminRow, ""},
	{"POST /api/watchet/hub/backups/targets/{id}/approve", hubRow(200), "backup.target_approve"},
	{"POST /api/watchet/hub/backups/targets/{id}/cancel", hubRow(200), ""},
	{"GET /api/watchet/agent/self", agentSelfRow, ""},
	{"POST /api/watchet/restic/{server}/{$}", resticRow, ""},
	{"GET /api/watchet/restic/{server}/config", resticRow, ""},
	{"POST /api/watchet/restic/{server}/config", resticRow, ""},
	{"DELETE /api/watchet/restic/{server}/config", resticRow, ""},
	{"GET /api/watchet/restic/{server}/{type}/{$}", resticRow, ""},
	{"GET /api/watchet/restic/{server}/{type}/{name}", resticRow, ""},
	{"POST /api/watchet/restic/{server}/{type}/{name}", resticRow, ""},
	{"DELETE /api/watchet/restic/{server}/{type}/{name}", resticRow, ""},
	{"POST /api/watchet/agent/enroll", [6]int{403, 403, 403, 403, 403, 403}, ""},
	{"GET /api/watchet/agent/ws", [6]int{401, 401, 401, 401, 401, -1}, ""},
	{"GET /api/watchet/self/metrics", [6]int{401, 401, 401, 401, 401, 200}, ""},
	{"GET /{path...}", publicRow, ""},
	{"GET /api/watchet/w/{ws}/t-member", [6]int{401, 404, 200, 200, 403, 401}, ""},
	{"POST /api/watchet/w/{ws}/t-dev", [6]int{401, 404, 403, 200, 403, 401}, ""},
}

func TestS0_HTTP_2_CompleteRouteInventory(t *testing.T) {
	probes := new(matrixProbes)
	apptest.New(t, apptest.WithModules(probes))
	rows := make(map[string]bool, len(matrix))
	for _, row := range matrix {
		if rows[row.pattern] {
			t.Errorf("duplicate matrix route %s", row.pattern)
		}
		rows[row.pattern] = true
	}
	for _, route := range probes.router.Routes() {
		if !rows[route.Pattern] {
			t.Errorf("registered route has no matrix row: %s", route.Pattern)
		}
		delete(rows, route.Pattern)
	}
	for route := range rows {
		t.Errorf("matrix row has no registered route: %s", route)
	}
}

type matrixFixture struct {
	t                           *testing.T
	router                      *httpx.Router
	h                           *apptest.Hub
	seed                        apptest.Seed
	clients                     []*apptest.Client
	serverID, agentToken        string
	resticServerID              string
	siteID, sslID               string
	heartbeatID, pingToken      string
	projectID, issueID, eventID string
}

func newMatrixFixture(t *testing.T, pattern string) matrixFixture {
	env := map[string]string{
		"WATCHET_MIN_FREE_MB": "0",
		"WATCHET_PUBLIC_URL":  "",
	}
	if serverMatrixRoute(pattern) {
		env["WATCHET_MACHINE_URL"] = "https://machine.test"
	}
	probes := new(matrixProbes)
	opts := []apptest.Option{apptest.WithAdmin(), apptest.WithAgents(), apptest.WithModules(probes), apptest.WithEnv(env)}
	if strings.Contains(pattern, "/sites") || strings.Contains(pattern, "/ssl") {
		opts = append(opts, apptest.WithFakeNet(true))
	}
	if strings.Contains(pattern, "/hub/telegram-bot") {
		opts = append(opts, apptest.WithTelegram())
	}
	h := apptest.New(t, opts...)
	s := h.Seed()
	h.Exec(t, `INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated) VALUES
		('mx-ch-w', ?, 'Channel', 'telegram', 'sealed', 0, 0), ('mx-ch-h', NULL, 'Channel', 'telegram', 'sealed', 0, 0)`, s.W.ID)
	h.Exec(t, `INSERT INTO telegram_links (id, code_hash, workspace_id, created_by, lang, tz, enabled, is_default, for_group,
		expires_ms, created, updated) SELECT 'mx-link-w', randomblob(32), ?, id, 'en', 'UTC', 1, 1, 0, 0, 0, 0 FROM users
		WHERE email = 'dev@test.local' UNION ALL SELECT 'mx-link-h', randomblob(32), NULL, id, 'en', 'UTC', 1, 1, 0, 0, 0, 0
		FROM users WHERE email = 'dev@test.local'`, s.W.ID)
	h.Exec(t, `INSERT INTO alert_rules (id, workspace_id, name, kind, target_type, target_id, created, updated) VALUES
		('mx-rule-w', ?, 'Rule', 'matrix_down', 'matrix', 'fixture', 0, 0), ('mx-rule-h', NULL, 'Rule', 'hub_health', 'hub', 'hub', 0, 0)`, s.W.ID)
	h.Exec(t, `INSERT INTO incidents (id, workspace_id, source_type, source_id, kind, severity, state, dedupe_key, url,
		started_ms, last_seen_ms, created, updated) VALUES
		('mx-inc-w', ?, 'matrix', 'fixture', 'matrix_down', 'warning', 'open', 'mx-w', '/w/fixture', 0, 0, 0, 0),
		('mx-inc-h', NULL, 'hub', 'hub', 'hub_health', 'critical', 'open', 'mx-h', '/admin/system', 0, 0, 0, 0)`, s.W.ID)
	f := matrixFixture{t: t, router: probes.router, h: h, seed: s, clients: []*apptest.Client{h.Anon(), s.Other, s.Obs, s.Dev, s.Adm, s.Mach}}
	if strings.Contains(pattern, "/groups") {
		h.Exec(t, `INSERT INTO item_groups (id, workspace_id, name, created, updated) VALUES ('mx-group', ?, 'Matrix group', 0, 0)`, s.W.ID)
	}
	if strings.Contains(pattern, "/report-schedules") || strings.HasSuffix(pattern, "/reports/send") {
		h.Exec(t, `INSERT INTO notification_channels (id, workspace_id, name, type, config, enabled, created, updated)
			VALUES ('mx-report-channel', ?, 'Matrix channel', 'telegram', '{}', 0, 0, 0)`, s.W.ID)
		h.Exec(t, `INSERT INTO report_schedules (id, workspace_id, name, scope, period, hour, time_zone, lang, form, next_ms, created, updated)
			VALUES ('mx-schedule', ?, 'Matrix report', 'all', 'week', 9, 'UTC', 'en', 'full', 9000000000000, 0, 0)`, s.W.ID)
		h.Exec(t, "INSERT INTO report_schedule_channels (schedule_id, channel_id) VALUES ('mx-schedule', 'mx-report-channel')")
		h.Exec(t, `INSERT INTO sites (id, workspace_id, name, url, check_ssl, paused, created, updated)
			VALUES ('mx-report-site', ?, 'Matrix site', 'http://shop.test/', 0, 1, 0, 0)`, s.W.ID)
		h.Exec(t, "INSERT OR REPLACE INTO site_state (site_id, status, status_since_ms) VALUES ('mx-report-site', 'paused', 0)")
	}
	if strings.Contains(pattern, "/status") || strings.Contains(pattern, "/messages") {
		h.Exec(t, `INSERT INTO status_pages (id, workspace_id, code, slug, title, lang, time_zone, enabled, created, updated)
			VALUES ('mx-page', ?, 'mx-page', 'matrix', 'Matrix page', 'en', 'UTC', 1, 0, 0)`, s.W.ID)
		h.Exec(t, "UPDATE workspaces SET limit_status_pages=10 WHERE id=?", s.W.ID)
		h.Exec(t, `INSERT INTO incident_messages (id, workspace_id, incident_id, text, created)
			VALUES ('mx-message', ?, 'mx-inc-w', 'Matrix message', 0)`, s.W.ID)
	}
	if strings.Contains(pattern, "/maintenance") {
		h.Exec(t, `INSERT INTO maintenance_windows (id, workspace_id, name, repeat, start_local, time_zone, duration_min, all_objects, created, updated)
			VALUES ('mx-window', ?, 'Matrix window', 'daily', '2026-01-01T03:00', 'UTC', 60, 1, 0, 0)`, s.W.ID)
		h.Exec(t, `INSERT INTO maintenance_runs (id, workspace_id, window_id, name, all_objects, start_ms, end_ms)
			VALUES ('mx-run', ?, 'mx-window', 'Matrix window', 1, 0, 9000000000000)`, s.W.ID)
	}
	if strings.Contains(pattern, "/sites") {
		r := s.Dev.Do("POST", matrixAPI+"/w/"+s.W.Slug+"/sites", map[string]string{"url": "http://localhost/"})
		f.want(r, 201, "")
		var item struct{ ID string }
		r.Decode(&item)
		f.siteID = item.ID
	}
	if strings.Contains(pattern, "/ssl") {
		r := s.Dev.Do("POST", matrixAPI+"/w/"+s.W.Slug+"/ssl", map[string]string{"host": "localhost"})
		f.want(r, 201, "")
		var item struct{ ID string }
		r.Decode(&item)
		f.sslID = item.ID
	}
	if strings.Contains(pattern, "/heartbeats") || strings.Contains(pattern, "/ping/") {
		r := s.Dev.Do("POST", matrixAPI+"/w/"+s.W.Slug+"/heartbeats", map[string]string{"name": "Matrix heartbeat"})
		f.want(r, 201, "")
		var item struct {
			ID      string
			PingURL string `json:"ping_url"`
		}
		r.Decode(&item)
		_, f.pingToken, _ = strings.Cut(item.PingURL, "/ping/")
		f.heartbeatID = item.ID
	}
	if strings.Contains(pattern, "/errors/") {
		base := matrixAPI + "/w/" + s.W.Slug + "/errors/projects"
		r := s.Dev.Do("POST", base, map[string]string{"name": "Matrix project"})
		f.want(r, 201, "")
		var project struct{ ID string }
		r.Decode(&project)
		f.projectID = project.ID
		r = s.Dev.Do("POST", base+"/"+project.ID+"/test-event", nil)
		f.want(r, 200, "")
		var event struct {
			ID      string `json:"event_id"`
			IssueID string `json:"issue_id"`
		}
		r.Decode(&event)
		f.issueID, f.eventID = event.IssueID, event.ID
	}
	return f
}

func serverMatrixRoute(pattern string) bool {
	return strings.Contains(pattern, "/servers") || strings.Contains(pattern, "/api/watchet/agent/") ||
		strings.Contains(pattern, "/api/{pid}/") ||
		strings.Contains(pattern, "/backups/") || strings.Contains(pattern, "/restic/")
}

func (f *matrixFixture) seedServer(row matrixRow) {
	f.t.Helper()
	if !serverMatrixRoute(row.pattern) {
		return
	}
	r := f.seed.Dev.Do("POST", matrixAPI+"/w/"+f.seed.W.Slug+"/servers", map[string]string{"name": "Matrix agent"})
	f.want(r, 201, "")
	var issue struct {
		Server struct{ ID string }
		Code   string `json:"enroll_code"`
	}
	r.Decode(&issue)
	r = f.h.Anon().Do("POST", matrixAPI+"/agent/enroll", map[string]string{"code": issue.Code, "hostname": "matrix"})
	f.want(r, 200, "")
	var enrolled struct{ Token string }
	r.Decode(&enrolled)
	f.serverID, f.agentToken = issue.Server.ID, enrolled.Token
	if strings.Contains(row.pattern, "/backups/") {
		f.h.Exec(f.t, `INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,updated)
VALUES ('mx-repo',?,?,'Matrix agent','restic/'||?,1,1)`, f.seed.W.ID, f.serverID, f.serverID)
		f.h.Exec(f.t, "INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('mx-source',?,'db','sqlite',1,1)", f.serverID)
		f.h.Exec(f.t, "INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('mx-job','mx-source',1,1,1)")
		if strings.HasSuffix(row.pattern, "/cancel-pending") {
			f.h.Exec(f.t, `UPDATE backup_jobs SET retention_pending=retention,retention_effective_ms=? WHERE id='mx-job'`,
				f.h.Clock().Now().Add(24*time.Hour).UnixMilli())
		}
		if strings.Contains(row.pattern, "/backups/target") {
			// A current bucket, so proposing hub storage needs no probe, and a pending change to approve or cancel.
			f.h.Exec(f.t, `INSERT INTO backup_targets(id,workspace_id,kind,endpoint,bucket,access_key_id,state,proposed_by,
proposed_ms,approved_ms,effective_ms,applied_ms,updated)
VALUES ('mx-bucket',?,'bucket','https://s3.example.test','mx-bucket','MXKEY','active','mx',1,1,1,1,1)`, f.seed.W.ID)
			if row.pattern == targetKeyRoute {
				f.h.Exec(f.t, "UPDATE backup_targets SET endpoint='https://127.0.0.1:1',region='us-east-1' WHERE id='mx-bucket'")
			}
			if row.pattern != "POST /api/watchet/w/{ws}/backups/target" {
				f.h.Exec(f.t, `INSERT INTO backup_targets(id,workspace_id,kind,state,proposed_by,proposed_ms,updated)
SELECT 'mx-target',?,'hub','proposed',id,1,1 FROM users WHERE email='dev@test.local'`, f.seed.W.ID)
			}
		}
	}
	if strings.Contains(row.pattern, "/restic/") {
		r = f.seed.Dev.Do("POST", matrixAPI+"/w/"+f.seed.W.Slug+"/servers", map[string]string{"name": "Other Matrix agent"})
		f.want(r, 201, "")
		r.Decode(&issue)
		f.resticServerID = issue.Server.ID
	}
	if row.pattern == "POST /api/watchet/w/{ws}/servers/{id}/commands" ||
		strings.HasSuffix(row.pattern, "/run") || strings.HasSuffix(row.pattern, "/maintain") {
		if err := f.h.Agent(f.t, f.serverID, f.agentToken).Connect(f.t.Context()); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f matrixFixture) transition(action string) {
	f.t.Helper()
	w := f.seed.W.ID
	f.want(f.seed.Adm.Do("POST", matrixAPI+"/workspaces/"+w+"/"+action, nil, apptest.Confirm("workspace."+action, w)), 200, "")
}

func (f matrixFixture) want(r *apptest.Response, status int, code string) {
	f.t.Helper()
	if r.Status() != status || code != "" && r.Code() != code {
		f.t.Fatalf("got %d %s, want %d %s", r.Status(), r.Code(), status, code)
	}
}

func (f matrixFixture) user(email string) string {
	f.t.Helper()
	return f.h.Read(f.t, "SELECT id FROM users WHERE email = ?", email)[0]["id"].(string)
}

func (f matrixFixture) invite(scope string, actor int) (id, token string) {
	f.t.Helper()
	body := map[string]string{"email": fmt.Sprintf("invited%d@test.local", actor)}
	client, path, action, target := f.seed.Adm, "/workspace-invites", "workspace_invite.create", "hub"
	if scope != "" {
		body["role"] = "observer"
		client, path, action, target = f.seed.Dev, scope+"/invites", "invite.create", f.seed.W.ID
	}
	r := client.Do("POST", matrixAPI+path, body, apptest.Confirm(action, target))
	f.want(r, 201, "")
	var invite struct {
		Invite struct{ ID string }
		Link   string
	}
	r.Decode(&invite)
	_, token, _ = strings.Cut(invite.Link, "#")
	return invite.Invite.ID, token
}

type matrixRequest struct {
	method, path, target string
	body                 any
}

func (f matrixFixture) request(row matrixRow, actor int) matrixRequest {
	f.t.Helper()
	method, path, _ := strings.Cut(row.pattern, " ")
	w := f.seed.W
	scope := "/w/" + w.Slug
	userID := f.user("obs@test.local")
	email := "test-" + strconv.Itoa(actor) + "@test.local"
	id, target := w.ID, w.ID
	if strings.Contains(path, "/servers") {
		id = f.serverID
	}
	if strings.Contains(path, "/errors/projects/") {
		id, target = f.projectID, f.projectID
	}
	if strings.Contains(path, "/errors/issues/") {
		id = f.issueID
	}
	var body any
	if strings.Contains(path, "/backups/jobs/") {
		id = "mx-job"
		if method == http.MethodPatch {
			body = map[string]bool{"enabled": true}
		}
	}
	if strings.Contains(path, "/backups/repos/") {
		id, target = "mx-repo", "mx-repo"
	}
	if strings.Contains(path, "/groups/") {
		id = "mx-group"
	}
	if strings.Contains(path, "/maintenance/") {
		id = "mx-window"
	}
	if strings.Contains(path, "/report-schedules/") {
		id = "mx-schedule"
	}
	if strings.Contains(path, "/status-pages/") {
		id = "mx-page"
	}
	if strings.Contains(path, "/maintenance/runs/") {
		id = "mx-run"
	}
	if strings.Contains(path, "/backups/targets/") {
		id, target = "mx-target", "mx-target"
	}
	switch row.pattern {
	case "POST /api/watchet/w/{ws}/backups/target":
		body = map[string]string{"kind": "hub"}
	case targetLoginRoute:
		body = map[string]string{"auth": "password", "password": "matrix-password"}
	case targetHostKeyRoute:
		body = map[string]any{"host": "127.0.0.1", "port": 1}
	case targetKeyRoute:
		body = map[string]string{"access_key_id": "MXKEY2", "secret_access_key": "matrix-secret"}
	case "POST /api/watchet/w/{ws}/errors/projects", "PATCH /api/watchet/w/{ws}/errors/projects/{id}":
		body = map[string]string{"name": "Matrix update"}
	case "PATCH /api/watchet/w/{ws}/errors/issues/{id}":
		body = map[string]string{"status": "resolved"}
	case "POST /api/watchet/w/{ws}/errors/issues/bulk":
		body = map[string]any{"ids": []string{f.issueID}, "action": "resolve"}
	case "POST /api/watchet/w/{ws}/sites", "POST /api/watchet/w/{ws}/sites/test":
		body = map[string]string{"url": "http://localhost/"}
	case "POST /api/watchet/w/{ws}/sites/dns-records":
		// A server name that never resolves (RFC 6761): the answer is 200 with the class of the failure.
		body = map[string]string{"host": "example.com", "dns_type": "A", "dns_server": "ns.invalid"}
	case "POST /api/watchet/w/{ws}/ssl":
		body = map[string]string{"host": "another.test"}
	case "PATCH /api/watchet/w/{ws}/sites/{id}":
		body = map[string]string{"name": "Renamed"}
	case "PATCH /api/watchet/w/{ws}/ssl/{id}":
		body = map[string]bool{"enabled": false}
	}
	if strings.Contains(row.pattern, "/sites") {
		id = f.siteID
	}
	if strings.Contains(row.pattern, "/ssl") {
		id = f.sslID
	}
	if strings.Contains(row.pattern, "/heartbeats") {
		id, target = f.heartbeatID, f.heartbeatID
		if method != http.MethodGet && method != http.MethodDelete {
			body = map[string]string{"name": "Matrix heartbeat"}
		}
		if strings.HasSuffix(path, "/pause") || strings.HasSuffix(path, "/resume") || strings.HasSuffix(path, "/regenerate") {
			body = nil
		}
	}
	if strings.HasSuffix(path, "/sparklines") || strings.HasSuffix(path, "/sites/uptime") || strings.HasSuffix(path, "/projects/histogram") {
		path += "?ids=" + id
	}
	if strings.HasSuffix(path, "/backups/runs") {
		path += "?job_ids=mx-job"
	}
	if strings.Contains(path, "/reports/sla") {
		path += "?from=2025-12-01&to=2025-12-31"
	}
	if strings.HasSuffix(path, "/metrics/containers") {
		path += "?name=web"
	}
	if strings.HasSuffix(path, "/latency") {
		path += "?range=1h"
	}
	switch row.pattern {
	case "POST /api/watchet/w/{ws}/groups", "PATCH /api/watchet/w/{ws}/groups/{id}":
		body = map[string]string{"name": "New matrix group"}
	case "POST /api/watchet/w/{ws}/maintenance", "PATCH /api/watchet/w/{ws}/maintenance/{id}":
		body = map[string]any{
			"name": "New matrix window", "repeat": "daily", "start": "2026-01-01T03:00", "time_zone": "UTC", "duration_min": 60, "all": true,
		}
	case "POST /api/watchet/w/{ws}/status-pages", "PATCH /api/watchet/w/{ws}/status-pages/{id}":
		body = map[string]any{"title": "New matrix page", "slug": "matrix", "lang": "en", "time_zone": "UTC"}
	case "POST /api/watchet/w/{ws}/reports/send":
		body = map[string]any{
			"scope": "all", "from": "2025-12-01", "to": "2025-12-31", "time_zone": "UTC", "lang": "en", "form": "full",
			"channel_ids": []string{"mx-report-channel"},
		}
	case "POST /api/watchet/w/{ws}/report-schedules/{id}/send":
		body = map[string]any{}
	case "POST /api/watchet/w/{ws}/report-schedules", "PATCH /api/watchet/w/{ws}/report-schedules/{id}":
		body = map[string]any{
			"name": "New matrix report", "scope": "all", "period": "week", "hour": 9, "time_zone": "UTC", "lang": "en", "form": "full",
			"channel_ids": []string{"mx-report-channel"},
		}
	case "POST /api/watchet/w/{ws}/maintenance/start":
		body = map[string]any{"name": "New matrix window", "duration_min": 60, "all": true}
	case "POST /api/watchet/w/{ws}/sites/bulk":
		body = map[string]any{"action": "pause", "ids": []string{f.siteID}}
	case "POST /api/watchet/w/{ws}/ssl/bulk":
		body = map[string]any{"action": "pause", "ids": []string{f.sslID}}
	case "POST /api/watchet/w/{ws}/servers/bulk":
		body = map[string]any{"action": "unmute", "ids": []string{f.serverID}}
	case "POST /api/watchet/w/{ws}/heartbeats/bulk":
		body = map[string]any{"action": "pause", "ids": []string{f.heartbeatID}}
	case "POST /api/watchet/agent/enroll":
		body = map[string]string{"code": "invalid", "hostname": "matrix"}
	case "POST /api/watchet/w/{ws}/servers":
		body = map[string]string{"name": "New matrix server"}
	case "GET /api/watchet/w/{ws}/servers/{id}/commands", "POST /api/watchet/w/{ws}/servers/{id}/commands":
		id = f.serverID
		if method == http.MethodPost {
			body = map[string]any{"name": "agent.info", "args": map[string]any{}}
		}
	case "GET /api/watchet/w/{ws}/servers/{id}", "PATCH /api/watchet/w/{ws}/servers/{id}",
		"POST /api/watchet/w/{ws}/servers/{id}/rotate-token", "DELETE /api/watchet/w/{ws}/servers/{id}":
		id, target = f.serverID, f.serverID
		if method == http.MethodPatch {
			body = map[string]any{"name": "Updated matrix server", "docker_enabled": true, "send_interval_s": 40}
		}
	case "POST /api/watchet/auth/login":
		body = map[string]string{"email": apptest.AdminEmail, "password": apptest.Password}
	case "DELETE /api/watchet/auth/sessions/{id}":
		if actor >= 1 && actor <= 4 {
			var me struct{ Session struct{ ID string } }
			f.clients[actor].Do("GET", matrixAPI+"/me", nil).Decode(&me)
			id = me.Session.ID
		}
	case "POST /api/watchet/auth/confirm":
		body = map[string]string{"password": apptest.Password, "action": "workspace.suspend", "target": w.ID}
	case "PATCH /api/watchet/account":
		body = map[string]string{"name": "Updated Name"}
	case "POST /api/watchet/account/password":
		body = map[string]string{"current": apptest.Password, "new": "changed fixture password"}
	case "POST /api/watchet/auth/login/totp":
		body = map[string]string{"ticket": "wtt_unknown", "code": "000000"}
	case "POST /api/watchet/account/totp/setup":
		body = map[string]string{"password": apptest.Password}
	case "POST /api/watchet/account/totp/enable":
		body = map[string]string{"code": "000000"}
	case "POST /api/watchet/account/totp/disable", "POST /api/watchet/account/totp/recovery-codes":
		body = map[string]string{"password": apptest.Password, "code": "000000"}
	case "DELETE /api/watchet/users/{id}/totp":
		id, target = userID, userID
	case "PATCH /api/watchet/w/{ws}/settings":
		body = map[string]bool{"totp_required": false}
	case "PATCH /api/watchet/settings":
		body, target = map[string]string{"machine_url": "https://machine.test.local"}, "global"
		if row.action == "settings.netcheck" {
			body = map[string]string{"netcheck_targets": "192.0.2.1:443"}
		}
		if row.action == "settings.retention" {
			body = map[string]int{"self_backup_keep": 6}
		}
	case "POST /api/watchet/workspaces":
		body = map[string]string{"name": "New Workspace", "slug": "new-workspace"}
	case "PATCH /api/watchet/workspaces/{id}":
		body = map[string]string{"name": "Renamed Workspace"}
	case "POST /api/watchet/w/{ws}/channels", "POST /api/watchet/hub/channels":
		body = map[string]any{"name": "New", "type": "telegram", "config": map[string]any{
			"bot_token": "123456:ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghij", "chat_id": -100123,
		}}
	case "GET /api/watchet/w/{ws}/channels/{id}", "DELETE /api/watchet/w/{ws}/channels/{id}", "POST /api/watchet/w/{ws}/channels/{id}/test":
		id = "mx-ch-w"
	case "PATCH /api/watchet/w/{ws}/channels/{id}":
		id, body = "mx-ch-w", map[string]string{"name": "Renamed"}
	case "GET /api/watchet/hub/channels/{id}", "DELETE /api/watchet/hub/channels/{id}", "POST /api/watchet/hub/channels/{id}/test":
		id = "mx-ch-h"
	case "PATCH /api/watchet/hub/channels/{id}":
		id, body = "mx-ch-h", map[string]string{"name": "Renamed"}
	case "GET /api/watchet/w/{ws}/telegram-links/{id}":
		id = "mx-link-w"
	case "GET /api/watchet/hub/telegram-links/{id}":
		id = "mx-link-h"
	case "PUT /api/watchet/hub/telegram-bot":
		body, target = map[string]string{"token": "123456:ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghij"}, "global"
	case "PUT /api/watchet/hub/smtp":
		body, target = map[string]any{
			"host": "smtp.example.com", "port": 587, "security": "starttls", "from": "alerts@example.com", "daily_limit": 300,
		}, "global"
	case "DELETE /api/watchet/hub/telegram-bot", "DELETE /api/watchet/hub/smtp":
		target = "global"
	case "POST /api/watchet/w/{ws}/telegram-links", "POST /api/watchet/hub/telegram-links", "POST /api/watchet/hub/smtp/test":
		body = map[string]string{}
	case "POST /api/watchet/w/{ws}/alert-rules":
		body = map[string]string{"name": "Override", "kind": "matrix_down", "target_type": "matrix", "target_id": "new"}
	case "POST /api/watchet/hub/alert-rules":
		body = map[string]string{"name": "Override", "kind": "matrix_hub", "target_type": "hub", "target_id": "hub"}
	case "GET /api/watchet/w/{ws}/alert-rules/{id}", "DELETE /api/watchet/w/{ws}/alert-rules/{id}":
		id = "mx-rule-w"
	case "PATCH /api/watchet/w/{ws}/alert-rules/{id}":
		id, body = "mx-rule-w", map[string]int{"repeat_s": 600}
	case "GET /api/watchet/hub/alert-rules/{id}", "DELETE /api/watchet/hub/alert-rules/{id}":
		id = "mx-rule-h"
	case "PATCH /api/watchet/hub/alert-rules/{id}":
		id, body = "mx-rule-h", map[string]int{"repeat_s": 600}
	case "GET /api/watchet/w/{ws}/incidents/{id}", "POST /api/watchet/w/{ws}/incidents/{id}/ack",
		"GET /api/watchet/w/{ws}/incidents/{id}/messages", "POST /api/watchet/w/{ws}/incidents/{id}/messages",
		"DELETE /api/watchet/w/{ws}/incidents/{id}/messages/{message}":
		id = "mx-inc-w"
		if row.pattern == "POST /api/watchet/w/{ws}/incidents/{id}/messages" {
			body = map[string]any{"text": "New matrix message"}
		}
	case "GET /api/watchet/hub/incidents/{id}", "POST /api/watchet/hub/incidents/{id}/ack":
		id = "mx-inc-h"
	case "PATCH /api/watchet/workspaces/{id}/limits":
		body = map[string]any{"limits": map[string]int{"channels": 5}}
	case "PATCH /api/watchet/w/{ws}/members/{userId}":
		body, target = map[string]string{"role": "developer"}, w.ID+":"+userID
	case "DELETE /api/watchet/w/{ws}/members/{userId}":
		// The developer removes the observer. The administrator then removes the developer.
		if actor == 4 && row.expect[3] == 204 {
			userID = f.user("dev@test.local")
		}
		target = w.ID + ":" + userID
	case "POST /api/watchet/w/{ws}/members/self":
		body = map[string]string{"role": "developer"}
	case "POST /api/watchet/w/{ws}/invites":
		body = map[string]string{"role": "observer", "email": email}
	case "POST /api/watchet/workspace-invites":
		body, target = map[string]string{"email": email}, "hub"
	case "POST /api/watchet/workspaces/{id}/owner":
		body = map[string]string{"user_id": userID}
	case "POST /api/watchet/w/{ws}/owner":
		body = map[string]string{"user_id": userID}
	case "POST /api/watchet/workspaces/{id}/ownership-invite":
		// A fresh workspace whose only member is its owner, the admin who created it.
		body = map[string]string{"email": email}
		if actor == 4 {
			var created struct{ ID string }
			r := f.seed.Adm.Do("POST", matrixAPI+"/workspaces", map[string]string{"name": "Owned", "slug": "owned-" + strconv.Itoa(f.owned())})
			f.want(r, 201, "")
			r.Decode(&created)
			id, target = created.ID, created.ID
		}
	case "DELETE /api/watchet/w/{ws}/invites/{id}":
		id, _ = f.invite(scope, actor)
	case "DELETE /api/watchet/workspace-invites/{id}":
		id, _ = f.invite("", actor)
	case "POST /api/watchet/join/view":
		_, token := f.invite(scope, actor)
		body = map[string]string{"token": token}
	case "POST /api/watchet/join/accept":
		_, token := f.invite(scope, actor)
		body = map[string]string{"token": token, "password": apptest.Password, "name": "Invited", "lang": "en", "tz": "UTC"}
	case "PATCH /api/watchet/users/{id}":
		body, id, target = map[string]bool{"disabled": true}, userID, userID
		if row.action == "user.admin" {
			body = map[string]bool{"is_admin": true}
		}
	}
	path = strings.NewReplacer("{id}", id, "{ws}", w.Slug, "{userId}", userID, "{arch}", "arm64", "{slug}", "mx-page", "{message}", "mx-message",
		"{path...}", "", "{pid}", "1", "{$}", "", "{eventId}", f.eventID,
		"{server}", f.resticServerID, "{token}", f.pingToken, "{rest...}", "nope", "{type}", "snapshots", "{name}", strings.Repeat("a", 64)).Replace(path)
	return matrixRequest{method, path, target, body}
}

func TestS0_MAT_1_S1_MAT_3_S2_MAT_1_S3_MAT_1_S4_MAT_1_S5_MAT_1_ActiveMatrix(t *testing.T) {
	for _, row := range matrix {
		t.Run(row.pattern, func(t *testing.T) {
			t.Parallel()
			f := newMatrixFixture(t, row.pattern)
			f.seedServer(row)
			switch row.action {
			case "workspace.resume":
				f.transition("suspend")
			case "workspace.restore":
				f.transition("delete")
			}
			f.exercise(row, "")
		})
	}
}

func (f matrixFixture) exercise(row matrixRow, state string) {
	f.t.Helper()
	names := []string{"anon", "other", "obs", "dev", "adm", "mach"}
	for actor, client := range f.clients {
		want := row.expect[actor]
		if want == 0 {
			continue
		}
		f.t.Run(names[actor], func(t *testing.T) {
			req := f.request(row, actor)
			var code string
			switch {
			case state == "deleted" && (actor == 2 || actor == 3):
				want, code = 404, "not_found"
			case state == "deleted" && actor == 4 && req.method != "GET" && want < 300:
				want, code = 409, "workspace_deleted"
			case state == "suspended" && actor == 3 && req.method != "GET" && (want < 300 || row.pattern == targetKeyRoute || row.pattern == targetLoginRoute || row.pattern == targetHostKeyRoute):
				want, code = 409, "workspace_suspended"
			}
			var opts []apptest.ReqOption
			if row.action != "" && actor >= 1 && actor <= 4 {
				opts = append(opts, apptest.Confirm(row.action, req.target))
			}
			if actor == 5 && f.agentToken != "" {
				opts = append(opts, f.machineCredentials(row))
			}
			got := f.call(client, req, opts...)
			if want == -1 && got.Status() >= 400 && got.Status() < 500 && got.Status() != 401 && got.Status() != 403 {
				return
			}
			if got.Status() != want || code != "" && got.Code() != code {
				t.Fatalf("got %d %s, want %d %s", got.Status(), got.Code(), want, code)
			}
			if actor >= 1 && actor <= 4 && (row.expect == resticRow || row.pattern == "GET /api/watchet/agent/self") {
				f.want(f.call(client, req, f.machineCredentials(row)), row.expect[5], "")
			}
		})
	}
}

func (f matrixFixture) machineCredentials(row matrixRow) apptest.ReqOption {
	if row.expect == resticRow {
		pair := base64.StdEncoding.EncodeToString([]byte(f.serverID + ":" + f.agentToken))
		return apptest.Header("Authorization", "Basic "+pair)
	}
	return apptest.Header("Authorization", "Bearer "+f.agentToken)
}

func (f matrixFixture) call(client *apptest.Client, req matrixRequest, opts ...apptest.ReqOption) *apptest.Response {
	if !strings.HasSuffix(req.path, "/check-now") && !strings.HasSuffix(req.path, "/sites/test") &&
		!strings.HasSuffix(req.path, "/sites/dns-records") {
		return client.Do(req.method, req.path, req.body, opts...)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := clock.Real().NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C():
				f.h.Clock().Advance(250 * time.Millisecond)
			}
		}
	}()
	defer func() { close(stop); <-done }()
	return client.Do(req.method, req.path, req.body, opts...)
}

func TestS0_MAT_2_SuspendedMatrix(t *testing.T) { workspaceStateMatrix(t, "suspend", "suspended") }

func TestS0_MAT_3_DeletedMatrix(t *testing.T) { workspaceStateMatrix(t, "delete", "deleted") }

func workspaceStateMatrix(t *testing.T, action, state string) {
	for _, row := range matrix {
		if !strings.Contains(row.pattern, "{ws}") {
			continue
		}
		t.Run(row.pattern, func(t *testing.T) {
			t.Parallel()
			f := newMatrixFixture(t, row.pattern)
			// Supply open invite targets before the workspace changes state.
			f.seedServer(row)
			if row.pattern == "DELETE /api/watchet/w/{ws}/invites/{id}" {
				f.workspaceInviteMatrix(row, action, state)
				return
			}
			f.transition(action)
			f.exercise(row, state)
		})
	}
}

func (f matrixFixture) workspaceInviteMatrix(row matrixRow, action, state string) {
	f.t.Helper()
	path := matrixAPI + "/w/" + f.seed.W.Slug + "/invites/"
	var ids [6]string
	for actor := range ids {
		ids[actor], _ = f.invite("/w/"+f.seed.W.Slug, actor)
	}
	f.transition(action)
	for actor, client := range f.clients {
		want, code := row.expect[actor], ""
		if state == "deleted" && (actor == 2 || actor == 3) {
			want, code = 404, "not_found"
		}
		if state == "deleted" && actor == 4 && want < 300 || state == "suspended" && actor == 3 {
			want, code = 409, "workspace_"+state
		}
		f.want(client.Do("DELETE", path+ids[actor], nil), want, code)
	}
}

func TestS0_MAT_4_LossOfAccess(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(disabled), func(t *testing.T) {
			f := newMatrixFixture(t, "")
			id := f.user("dev@test.local")
			w := f.seed.W
			path := matrixAPI + "/w/" + w.Slug + "/members"
			f.want(f.seed.Dev.Do("GET", path, nil), 200, "")
			if disabled {
				f.want(f.seed.Adm.Do("PATCH", matrixAPI+"/users/"+id, map[string]bool{"disabled": true}, apptest.Confirm("user.status", id)), 200, "")
				f.want(f.seed.Dev.Do("GET", path, nil), 401, "unauthenticated")
				return
			}
			// A hub admin acts in a workspace only through their own membership (D-5).
			f.want(f.seed.Adm.Do("DELETE", path+"/"+id, nil, apptest.Confirm("member.remove", w.ID+":"+id)), 403, "not_member")
			f.want(f.seed.Adm.Do("POST", path+"/self", map[string]string{"role": "developer"}, apptest.Confirm("member.self", w.ID)), 200, "")
			f.want(f.seed.Adm.Do("DELETE", path+"/"+id, nil, apptest.Confirm("member.remove", w.ID+":"+id)), 204, "")
			f.want(f.seed.Dev.Do("GET", path, nil), 404, "not_found")
		})
	}
}

func TestS0_MAT_5_ConfirmationMatrix(t *testing.T) {
	rows := append([]matrixRow(nil), matrix...)
	rows = append(rows, matrixRow{"PATCH /api/watchet/users/{id}", adminRow, "user.admin"},
		matrixRow{"PATCH /api/watchet/settings", adminRow, "settings.netcheck"},
		matrixRow{"PATCH /api/watchet/settings", adminRow, "settings.retention"})
	for _, row := range rows {
		if row.action == "" {
			continue
		}
		t.Run(row.action, func(t *testing.T) {
			t.Parallel()
			f := newMatrixFixture(t, row.pattern)
			f.seedServer(row)
			client, actor := f.seed.Adm, 4
			hubAction := row.action == "backup.target_approve"
			if strings.HasPrefix(row.action, "server.") || strings.HasPrefix(row.action, "errors.") || strings.HasPrefix(row.action, "backup.") && !hubAction ||
				strings.HasPrefix(row.action, "heartbeat.") || strings.HasPrefix(row.action, "invite.") || row.action == "member.update" || row.action == "member.remove" {
				client, actor = f.seed.Dev, 3
			}
			expected := row.expect[actor]
			switch row.action {
			case "workspace.resume":
				f.transition("suspend")
			case "workspace.restore":
				f.transition("delete")
			}
			req := f.request(row, actor)
			send := func(token string) *apptest.Response {
				return client.Do(req.method, req.path, req.body, apptest.Header("X-Watchet-Confirm", token))
			}
			issue := func(client *apptest.Client, action, target string) string {
				var body struct {
					Token string `json:"confirm_token"`
				}
				r := client.Do("POST", matrixAPI+"/auth/confirm", map[string]string{
					"password": apptest.Password, "action": action, "target": target,
				})
				f.want(r, 200, "")
				r.Decode(&body)
				return body.Token
			}
			f.want(send(""), 403, "confirm_required")
			other := "workspace.suspend"
			if row.action == other {
				other = "workspace.delete"
			}
			f.want(send(issue(client, other, req.target)), 403, "confirm_invalid")
			f.want(send(issue(client, row.action, f.seed.W2.ID+":different")), 403, "confirm_invalid")
			email := apptest.AdminEmail
			if client == f.seed.Dev {
				email = "dev@test.local"
			}
			second := f.h.Login(email, apptest.Password)
			f.want(send(issue(second, row.action, req.target)), 403, "confirm_invalid")
			expired := issue(client, row.action, req.target)
			f.h.Clock().Advance(5*time.Minute + time.Millisecond)
			f.want(send(expired), 403, "confirm_invalid")
			valid := issue(client, row.action, req.target)
			f.want(send(valid), expected, "")
			if row.pattern == targetKeyRoute {
				f.want(send(valid), expected, "probe_failed")
				return
			}
			if row.pattern == targetLoginRoute {
				// The workspace has no SFTP storage: nothing was written, so the token is still good.
				f.want(send(valid), expected, "invalid_state")
				return
			}
			switch row.action {
			case "settings.urls":
				req.body = map[string]string{"machine_url": "https://another-machine.test.local"}
			case "settings.netcheck":
				req.body = map[string]string{"netcheck_targets": "192.0.2.2:443"}
			case "settings.retention":
				req.body = map[string]int{"self_backup_keep": 5}
			}
			if row.action == "server.delete" {
				f.want(send(valid), 404, "not_found")
			} else {
				f.want(send(valid), 403, "confirm_invalid")
			}
		})
	}
}

// TestS1_MAT_1_AlertingRowsFollowTheSpec checks that every Stage 1 route has the row class of the Stage 1 matrix;
// TestS0_MAT_1..3 exercise those rows against the running hub.
func TestS1_MAT_1_AlertingRowsFollowTheSpec(t *testing.T) {
	t.Parallel()
	stage1 := []string{"/channels", "/alert-rules", "/incidents", "/notifications", "/dashboard/", "/limits", "/hub/netcheck"}
	seen := 0
	for _, row := range matrix {
		if !slices.ContainsFunc(stage1, func(part string) bool { return strings.Contains(row.pattern, part) }) ||
			strings.Contains(row.pattern, "/messages") { // the messages of status pages are of Stage 21
			continue
		}
		seen++
		method, _, _ := strings.Cut(row.pattern, " ")
		success := row.expect[3]
		if !strings.Contains(row.pattern, "{ws}") {
			success = row.expect[4]
		}
		var want [6]int
		switch {
		case !strings.Contains(row.pattern, "{ws}"):
			want = hubRow(success)
		case method == http.MethodGet:
			want = wsReadRow
		default:
			want = wsWriteRow(success)
		}
		if row.expect != want || success < 200 || success > 299 {
			t.Errorf("%s: row %v, want %v", row.pattern, row.expect, want)
		}
	}
	if seen != 34 {
		t.Errorf("Stage 1 routes in the matrix = %d, want 34 (routes 44–77)", seen)
	}
}

// owned returns a number unused by any workspace slug yet.
func (f matrixFixture) owned() int {
	return int(f.h.Read(f.t, "SELECT count(*) AS n FROM workspaces")[0]["n"].(int64))
}
