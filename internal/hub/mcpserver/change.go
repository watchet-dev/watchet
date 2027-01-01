package mcpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const maxMuteMinutes = 365 * 24 * 60

// muted are the kinds of objects a tool can mute: the route of each and the right it asks for.
var muted = []struct{ kind, route, right string }{
	{"site", "/sites/", workspaces.PermSitesManage},
	{"ssl", "/ssl/", workspaces.PermSitesManage},
	{"server", "/servers/", workspaces.PermServersManage},
	{"heartbeat", "/heartbeats/", workspaces.PermHeartbeatsManage},
}

type maintenanceInput struct {
	Action  string   `json:"action" jsonschema:"start or end"`
	Name    string   `json:"name,omitempty" jsonschema:"start: what is being done, shown to the team"`
	Minutes int      `json:"minutes,omitempty" jsonschema:"start: how long it lasts"`
	All     bool     `json:"all,omitempty" jsonschema:"start: true for the whole workspace, otherwise name the objects"`
	Objects []target `json:"objects,omitempty" jsonschema:"start: the objects under maintenance"`
	Repeat  string   `json:"request_id,omitempty" jsonschema:"start: an ID of your choice; the same call repeated with it starts no second maintenance"`
	Run     string   `json:"run_id,omitempty" jsonschema:"end: the ID from maintenance_running of get_overview; may be left out when only one is running"`
}

type target struct {
	Type string `json:"type" jsonschema:"site, server, heartbeat or group"`
	ID   string `json:"id"`
}

type muteInput struct {
	Type    string `json:"type" jsonschema:"site, ssl, server or heartbeat"`
	ID      string `json:"id"`
	Minutes int    `json:"minutes" jsonschema:"how long no alerts are sent about it, up to a year; 0 ends the silence"`
}

func changing(name, title, description string, repeatable bool) mcp.Tool {
	return mcp.Tool{Name: name, Title: title, Description: description, Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(false), IdempotentHint: repeatable, OpenWorldHint: new(false),
	}}
}

// changeTools are offered to a token that has the right each asks for (S27-TLS-2). None deletes anything.
func (c *caller) changeTools(s *mcp.Server, token auth.APIToken) {
	if token.Allows(workspaces.PermMaintenanceManage) {
		add(s, changing("maintenance", "Maintenance",
			"Starts maintenance now or ends it: while it runs, the objects in it send no alerts.", false), c.maintenance)
	}
	var kinds []string
	for _, m := range muted {
		if token.Allows(m.right) {
			kinds = append(kinds, m.kind)
		}
	}
	if len(kinds) > 0 {
		add(s, changing("mute", "Mute",
			"Stops the alerts about one object for some minutes, or lets them through again. This token may mute: "+strings.Join(kinds, ", ")+".", true), c.mute)
	}
	if token.Allows(workspaces.PermAlertsManage) {
		add(s, changing("acknowledge_incident", "Acknowledge an incident",
			"Marks an open incident as seen in the name of the token's owner; its reminders stop.", true), func(in byID) (any, error) {
			return c.send(http.MethodPost, "/incidents/"+segment(in.ID)+"/ack", nil)
		})
	}
	if token.Allows(workspaces.PermSitesManage) {
		add(s, changing("check_site", "Check a site", "Checks a site now and waits for the result, which can take a minute.", true), func(in byID) (any, error) {
			result, err := c.send(http.MethodPost, "/sites/"+segment(in.ID)+"/check-now", nil)
			if err != nil {
				return nil, err
			}
			return view("sites.CheckResult", result), nil
		})
	}
}

func (c *caller) maintenance(in maintenanceInput) (any, error) {
	switch in.Action {
	case "start":
		body := object{"name": in.Name, "duration_min": in.Minutes, "all": in.All, "items": append([]target{}, in.Objects...)}
		if in.Repeat != "" {
			body["rid"] = requestID("/maintenance/start", in.Repeat, body)
		}
		window, err := c.send(http.MethodPost, "/maintenance/start", body)
		if err != nil {
			return nil, err
		}
		if in.Repeat != "" {
			if err := c.stillRuns(window.text("id")); err != nil {
				return nil, err
			}
		}
		return view("windows.Window", window), nil
	case "end":
		run, err := c.runToEnd(in.Run)
		if err != nil {
			return nil, err
		}
		ended, err := c.send(http.MethodPost, "/maintenance/runs/"+segment(run)+"/end", nil)
		if err != nil {
			return nil, err
		}
		return view("windows.Run", ended), nil
	default:
		return nil, errors.New("action: expected start or end")
	}
}

// stillRuns refuses to report a maintenance as started when the repeated call found one that is over (S27-TLS-3).
func (c *caller) stillRuns(window string) error {
	overview, err := c.get("/maintenance", nil)
	if err != nil {
		return err
	}
	running, _ := overview["running"].([]any)
	if slices.ContainsFunc(running, func(item any) bool { run, _ := item.(map[string]any); return run["window_id"] == window }) {
		return nil
	}
	return errors.New("request_id: the maintenance this call started is over, and no new one was started; choose another request_id")
}

// runToEnd returns the named run, or the only one that is running.
func (c *caller) runToEnd(id string) (string, error) {
	if id != "" {
		return id, nil
	}
	overview, err := c.get("/maintenance", nil)
	if err != nil {
		return "", err
	}
	running := list("windows.Run", overview["running"])
	if len(running) == 1 {
		return running[0].text("id"), nil
	}
	names := make([]string, len(running))
	for i, run := range running {
		names[i] = fmt.Sprintf("%s (%s)", run.text("id"), run.text("name"))
	}
	if len(names) == 0 {
		return "", errors.New("no maintenance is running")
	}
	return "", errors.New("run_id: several are running: " + strings.Join(names, ", "))
}

func (c *caller) mute(in muteInput) (any, error) {
	if in.Minutes < 0 || in.Minutes > maxMuteMinutes {
		return nil, fmt.Errorf("minutes: expected 0 to %d", maxMuteMinutes)
	}
	at := slices.IndexFunc(muted, func(m struct{ kind, route, right string }) bool { return m.kind == in.Type })
	if at < 0 {
		return nil, errors.New("type: expected site, ssl, server or heartbeat")
	}
	var until *int64
	if in.Minutes > 0 {
		until = new(c.clock.Now().Add(time.Duration(in.Minutes) * time.Minute).UnixMilli())
	}
	changed, err := c.send(http.MethodPatch, muted[at].route+segment(in.ID), object{"muted_until_ms": until})
	if err != nil {
		return nil, err
	}
	out := object{"id": in.ID, "type": in.Type, "muted": in.Minutes > 0}
	if until, ok := changed["muted_until_ms"].(json.Number); ok {
		out["muted_until"], _ = moment("muted_until_ms", until)
	}
	return out, nil
}
