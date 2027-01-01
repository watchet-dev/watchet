package mcpserver

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultHours, maxHours = 24, 30 * 24
	// historyPoints is the most points a series is averaged down to: an assistant needs the shape, not every sample.
	historyPoints = 48
	maxFrames     = 30
)

type noInput struct{}

type byID struct {
	ID string `json:"id" jsonschema:"the ID, from a list or an incident's source_id"`
}

type paging struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"items per page, 1 to 100; 50 without it"`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor of the page before"`
}

func (p paging) query() url.Values {
	limit := p.Limit
	if limit == 0 {
		limit = 50
	}
	return filled("limit", strconv.Itoa(limit), "cursor", p.Cursor)
}

// filled makes a query of name and value pairs, without the empty ones.
func filled(pairs ...string) url.Values {
	query := url.Values{}
	for pair := range slices.Chunk(pairs, 2) {
		if value := pair[len(pair)-1]; value != "" {
			query.Set(pair[0], value)
		}
	}
	return query
}

func with(query url.Values, pairs ...string) url.Values {
	for name, values := range filled(pairs...) {
		query[name] = values
	}
	return query
}

func reading(name, title, description string) mcp.Tool {
	return mcp.Tool{Name: name, Title: title, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}}
}

type sitesInput struct {
	paging
	Status string `json:"status,omitempty" jsonschema:"up, down, degraded, unknown or paused"`
	Query  string `json:"query,omitempty" jsonschema:"part of the name or the address"`
}

type certificatesInput struct {
	paging
	State string `json:"state,omitempty" jsonschema:"pending, ok, expiring, expired, invalid or error"`
}

type serversInput struct {
	paging
	Query string `json:"query,omitempty" jsonschema:"part of the name"`
}

type serverInput struct {
	byID
	Hours int `json:"hours,omitempty" jsonschema:"how many hours of load history, 1 to 720; 24 without it"`
}

type incidentsInput struct {
	paging
	State      string `json:"state,omitempty" jsonschema:"open or resolved; both without it"`
	SourceType string `json:"source_type,omitempty" jsonschema:"site, ssl, server, heartbeat, backup_job, backup_repo or error_project"`
	SourceID   string `json:"source_id,omitempty" jsonschema:"only incidents of this object"`
}

type issuesInput struct {
	paging
	Project     string `json:"project,omitempty" jsonschema:"ID of an error project"`
	Status      string `json:"status,omitempty" jsonschema:"unresolved (without it), resolved, ignored or all"`
	Level       string `json:"level,omitempty" jsonschema:"fatal, error, warning, info or debug"`
	Environment string `json:"environment,omitempty"`
	Release     string `json:"release,omitempty"`
	Query       string `json:"query,omitempty" jsonschema:"part of the title or the place"`
}

type backupsInput struct {
	paging
	Server string `json:"server,omitempty" jsonschema:"ID of a server"`
}

// readTools are open to every token (S27-TLS-1).
func (c *caller) readTools(s *mcp.Server) {
	add(s, reading("get_overview", "Overview",
		"What is up and what is not in the whole workspace: counts per area, open incidents, running maintenance. Start here."), c.overview)
	add(s, reading("list_sites", "Sites", "Monitored sites, ports, pings and DNS records with their status, last answer and uptime."),
		func(in sitesInput) (any, error) {
			return c.page("sites.SiteItem", "/sites", with(in.query(), "status", in.Status, "q", in.Query))
		})
	add(s, reading("get_site", "Site", "One site: its check settings, uptime for several periods, certificate and latest incidents."), c.site)
	add(s, reading("list_certificates", "Certificates",
		"TLS certificates, the first to expire first: when each and its domain end, and what is wrong with it."),
		func(in certificatesInput) (any, error) {
			return c.page("sites.TargetView", "/ssl", with(in.query(), "state", in.State))
		})
	add(s, reading("list_servers", "Servers", "Servers with their connection and current CPU, memory, disk and load."), c.servers)
	add(s, reading("get_server", "Server", "One server: current metrics, disks, containers, and the history of its load."), c.server)
	add(s, reading("list_incidents", "Incidents", "Incidents, newest first: what broke, why, when it began and ended."),
		func(in incidentsInput) (any, error) {
			return c.page("Incident", "/incidents", with(in.query(), "state", in.State, "source_type", in.SourceType, "source_id", in.SourceID))
		})
	add(s, reading("list_issues", "Application errors",
		"Errors of applications, grouped into issues, with counts, releases and environments. An issue's project_id names its project in projects."),
		c.issues)
	add(s, reading("get_issue", "Application error",
		"One issue with the message, the stack trace and the tags of its newest event. Data about the visitor is left out."), c.issue)
	add(s, reading("list_backups", "Database backups", "Backup jobs of databases: schedule, last result, last success, size."), c.backups)
	add(s, reading("list_heartbeats", "Heartbeats", "Monitors of scheduled jobs, which report to the hub: status, last report, when the next is due."),
		func(in paging) (any, error) { return c.page("heartbeats.View", "/heartbeats", in.query()) })
	add(s, reading("list_status_pages", "Status pages", "Public status pages with their settings, what each shows and its address on the hub."), c.statusPages)
}

func (c *caller) page(kind, route string, query url.Values) (any, error) {
	answer, err := c.get(route, query)
	if err != nil {
		return nil, err
	}
	return page(kind, answer), nil
}

func (c *caller) overview(noInput) (any, error) {
	summary, err := c.get("/dashboard/summary", nil)
	if err != nil {
		return nil, err
	}
	incidents, err := c.get("/incidents", url.Values{"state": {"open"}, "limit": {"20"}})
	if err != nil {
		return nil, err
	}
	maintenance, err := c.get("/maintenance", nil)
	if err != nil {
		return nil, err
	}
	counts, unread := object{}, []string{}
	for area, tile := range summary {
		if tile == nil {
			unread = append(unread, area)
		}
		if numbers := numbersOf(tile); len(numbers) > 0 {
			counts[area] = numbers
		}
	}
	slices.Sort(unread)
	out := object{
		"now": c.clock.Now().UTC().Format(time.RFC3339), "counts": counts, "open_incidents": page("Incident", incidents),
		"maintenance_running": list("windows.Run", maintenance["running"]), "maintenance_planned": list("windows.Window", maintenance["items"]),
	}
	if len(unread) > 0 {
		out["could_not_be_read"] = unread
	}
	return out, nil
}

// numbersOf keeps the counts of a tile of the overview page and leaves out its rows, which other tools list.
func numbersOf(tile any) object {
	fields, _ := tile.(map[string]any)
	out := object{}
	for name, value := range fields {
		if number, ok := value.(json.Number); ok {
			out[name] = number
		}
	}
	return out
}

func (c *caller) site(in byID) (any, error) {
	site, err := c.get("/sites/"+segment(in.ID), nil)
	if err != nil {
		return nil, err
	}
	uptime, err := c.get("/sites/"+segment(in.ID)+"/uptime", nil)
	if err != nil {
		return nil, err
	}
	incidents, err := c.get("/incidents", url.Values{"source_type": {"site"}, "source_id": {in.ID}, "limit": {"10"}})
	if err != nil {
		return nil, err
	}
	out := view("sites.SiteView", site)
	out["uptime_pct"], out["incidents"] = uptime["uptime_pct"], list("Incident", incidents["items"])
	if id := site.text("ssl_target_id"); id != "" {
		target, err := c.get("/ssl/"+segment(id), nil)
		if err != nil {
			return nil, err
		}
		out["certificate"] = view("sites.TargetView", target)
	}
	return out, nil
}

func (c *caller) servers(in serversInput) (any, error) {
	servers, err := c.get("/servers", with(in.query(), "q", in.Query))
	if err != nil {
		return nil, err
	}
	live, err := c.get("/servers/live", nil)
	if err != nil {
		return nil, err
	}
	loads, _ := live["servers"].(map[string]any)
	out := page("servers.Server", servers)
	for _, server := range out["items"].([]object) {
		maps.Copy(server, view("hostmetrics.LiveResult servers", loads[server.text("id")]))
	}
	return out, nil
}

func (c *caller) server(in serverInput) (any, error) {
	hours := in.Hours
	if hours == 0 {
		hours = defaultHours
	}
	if hours < 1 || hours > maxHours {
		return nil, errors.New("hours: expected 1 to 720")
	}
	server, err := c.get("/servers/"+segment(in.ID), nil)
	if err != nil {
		return nil, err
	}
	latest, err := c.get("/servers/"+segment(in.ID)+"/latest", nil)
	if err != nil {
		return nil, err
	}
	now := c.clock.Now()
	series, err := c.get("/servers/"+segment(in.ID)+"/metrics", url.Values{
		"from": {strconv.FormatInt(now.Add(-time.Duration(hours)*time.Hour).UnixMilli(), 10)}, "to": {strconv.FormatInt(now.UnixMilli(), 10)},
		"fields": {"cpu,mem_used,load1"},
	})
	if err != nil {
		return nil, err
	}
	out := view("servers.Server", server)
	maps.Copy(out, view("hostmetrics.LatestResult", latest))
	for _, name := range []string{"sample", "docker"} {
		if latest[name] != nil {
			out[name] = view("hostmetrics.LatestResult "+name, latest[name])
		}
	}
	for _, name := range []string{"disks", "temps", "fans", "containers"} {
		if latest[name] != nil {
			out[name] = list("hostmetrics.LatestResult "+name, latest[name])
		}
	}
	out["history"] = history(series)
	return out, nil
}

// history averages the series of a server down to historyPoints.
func history(answer object) object {
	stamps, _ := answer["ts_ms"].([]any)
	series, _ := answer["series"].(map[string]any)
	size := (len(stamps) + historyPoints - 1) / historyPoints
	out := object{}
	if size == 0 {
		return out
	}
	times := []string{}
	for chunk := range slices.Chunk(stamps, size) {
		first, _ := chunk[0].(json.Number)
		at, _ := moment("ts_ms", first)
		times = append(times, at)
	}
	out["from"] = times
	for name, raw := range series {
		values, _ := raw.([]any)
		points := []any{}
		for chunk := range slices.Chunk(values, size) {
			points = append(points, average(chunk))
		}
		out[name] = points
	}
	return out
}

// average is nil for a time without samples.
func average(values []any) any {
	sum, n := 0.0, 0
	for _, value := range values {
		number, _ := value.(json.Number)
		if v, err := number.Float64(); err == nil {
			sum, n = sum+v, n+1
		}
	}
	if n == 0 {
		return nil
	}
	return math.Round(sum/float64(n)*100) / 100
}

func (c *caller) issues(in issuesInput) (any, error) {
	if in.Status == "" {
		in.Status = "unresolved"
	}
	issues, err := c.get("/errors/issues", with(in.query(), "project", in.Project, "status", in.Status, "level", in.Level,
		"environment", in.Environment, "release", in.Release, "q", in.Query))
	if err != nil {
		return nil, err
	}
	projects, err := c.get("/errors/projects", url.Values{"limit": {"100"}})
	if err != nil {
		return nil, err
	}
	out := page("errtrack.Issue", issues)
	out["projects"] = list("errtrack.ProjectDetail", projects["items"])
	return out, nil
}

func (c *caller) issue(in byID) (any, error) {
	route := "/errors/issues/" + segment(in.ID)
	issue, err := c.get(route, nil)
	if err != nil {
		return nil, err
	}
	out := view("errtrack.Issue", issue)
	events, err := c.get(route+"/events", url.Values{"limit": {"1"}})
	if err != nil {
		return nil, err
	}
	if items := list("errtrack.EventDetail", events["items"]); len(items) > 0 {
		event, err := c.get(route+"/events/"+segment(items[0].text("id")), nil)
		if err != nil {
			return nil, err
		}
		newest := view("errtrack.EventDetail", event)
		newest["exceptions"] = exceptions(event["exceptions"])
		out["newest_event"] = newest
	}
	return out, nil
}

// exceptions keep the last frames of each stack, the ones next to the error.
func exceptions(raw any) []object {
	items, _ := raw.([]any)
	out := list("errtrack.Exception", raw)
	for i, item := range items {
		fields, _ := item.(map[string]any)
		frames, _ := fields["frames"].([]any)
		out[i]["frames"] = list("errtrack.Frame", frames[max(0, len(frames)-maxFrames):])
	}
	return out
}

func (c *caller) statusPages(noInput) (any, error) {
	overview, err := c.get("/status-pages", nil)
	if err != nil {
		return nil, err
	}
	out := page("status.Page", overview)
	for _, item := range out["items"].([]object) {
		withAddress(item)
	}
	return out, nil
}

func (c *caller) backups(in backupsInput) (any, error) {
	jobs, err := c.get("/backups/jobs", with(in.query(), "server", in.Server))
	if err != nil {
		return nil, err
	}
	out := page("backups.JobView", jobs)
	items, _ := jobs["items"].([]any)
	for i, item := range items {
		fields, _ := item.(map[string]any)
		out["items"].([]object)[i]["source"] = view("backups.SourceDetails", fields["source"])
	}
	return out, nil
}
