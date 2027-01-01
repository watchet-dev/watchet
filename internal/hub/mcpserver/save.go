package mcpserver

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// saved names the object a call changes, or the call that creates one.
type saved struct {
	ID     string `json:"id,omitempty" jsonschema:"change this object and only the settings given here; a new one is created without it"`
	Repeat string `json:"request_id,omitempty" jsonschema:"create: an ID of your choice; the same call repeated with it creates no second object"`
}

// siteInput leaves out the headers, the body and tls_skip_verify (S27-SEC-4).
type siteInput struct {
	saved
	Type          *string     `json:"type,omitzero" jsonschema:"http (without it), tcp, ping or dns; cannot be changed later"`
	Name          *string     `json:"name,omitzero"`
	URL           *string     `json:"url,omitzero" jsonschema:"http only"`
	Host          *string     `json:"host,omitzero" jsonschema:"tcp, ping and dns: a domain name, or an IP address except for dns"`
	Port          *int        `json:"port,omitzero" jsonschema:"tcp only"`
	Interval      *int        `json:"interval_s,omitzero" jsonschema:"seconds between checks, 30 to 86400; 60 without it"`
	Timeout       *int        `json:"timeout_ms,omitzero" jsonschema:"1000 to 60000 and less than the interval; 10000 without it"`
	FailThreshold *int        `json:"fail_threshold,omitzero" jsonschema:"failed checks in a row until the site is down, 1 to 10; 2 without it"`
	Slow          *int        `json:"latency_threshold_ms,omitzero" jsonschema:"slower answers make the site degraded; 0 turns it off"`
	Tags          []string    `json:"tags,omitzero"`
	Method        *string     `json:"method,omitzero" jsonschema:"http: GET, HEAD or POST"`
	Status        *string     `json:"expected_status,omitzero" jsonschema:"http: such as 200 or 200-299,301; 200-399 without it"`
	Keyword       *string     `json:"keyword,omitzero" jsonschema:"http: a text to look for in the answer"`
	KeywordMode   *string     `json:"keyword_mode,omitzero" jsonschema:"http: contains or not_contains"`
	Conditions    []condition `json:"conditions,omitzero" jsonschema:"http: up to 10, all must hold; the list replaces the one before"`
	Redirects     *bool       `json:"follow_redirects,omitzero" jsonschema:"http"`
	CheckSSL      *bool       `json:"check_ssl,omitzero" jsonschema:"http: watch the certificate; on for a new https site"`
	CheckDomain   *bool       `json:"check_domain,omitzero" jsonschema:"http: watch the expiry of the domain"`
	DNSType       *string     `json:"dns_type,omitzero" jsonschema:"dns: A, AAAA, CNAME, MX, TXT, NS or CAA"`
	DNSMode       *string     `json:"dns_mode,omitzero" jsonschema:"dns: exact (without it) for these records only, contains for at least these, absent for none"`
	DNSRecords    []string    `json:"dns_records,omitzero" jsonschema:"dns: the expected records"`
	DNSServer     *string     `json:"dns_server,omitzero" jsonschema:"dns: the server to ask, the hub's own without it"`
}

type condition struct {
	Source string `json:"source" jsonschema:"json, header or body"`
	Name   string `json:"name,omitempty" jsonschema:"json: a path such as data.items[0].status; header: its name; nothing for body"`
	Op     string `json:"op" jsonschema:"json: equals, not_equals, contains, exists, not_exists, greater or less; header: equals, contains, exists or not_exists; body: contains or not_contains"`
	Value  string `json:"value,omitempty" jsonschema:"as text, numbers too; nothing for exists and not_exists"`
}

type certificateInput struct {
	ID          string  `json:"id,omitempty" jsonschema:"change this certificate and only the settings given here; a new one is created without it"`
	Host        *string `json:"host,omitzero" jsonschema:"create: a domain name or an IP address"`
	Port        *int    `json:"port,omitzero" jsonschema:"create: 443 without it"`
	Enabled     *bool   `json:"enabled,omitzero"`
	CheckDomain *bool   `json:"check_domain,omitzero" jsonschema:"watch the expiry of the domain too"`
	WarnDays    *int    `json:"warn_days,omitzero" jsonschema:"warn this many days before the end; 0 for the threshold of the whole hub"`
}

type heartbeatInput struct {
	saved
	Name     *string `json:"name,omitzero"`
	Kind     *string `json:"schedule_kind,omitzero" jsonschema:"period (without it) or cron"`
	Period   *int    `json:"period_s,omitzero" jsonschema:"period: seconds between reports, a day without it"`
	Cron     *string `json:"cron,omitzero" jsonschema:"cron: five fields"`
	TimeZone *string `json:"time_zone,omitzero" jsonschema:"cron: such as Europe/Berlin"`
	Grace    *int    `json:"grace_s,omitzero" jsonschema:"seconds a report may be late, an hour without it"`
}

type pageInput struct {
	saved
	Slug          *string    `json:"slug,omitzero" jsonschema:"the name in the address, lower case letters, digits and dashes; another one gives the page a new address and closes the old one"`
	Title         *string    `json:"title,omitzero"`
	Intro         *string    `json:"intro,omitzero"`
	Lang          *string    `json:"lang,omitzero" jsonschema:"auto (without it), en or ru"`
	TimeZone      *string    `json:"time_zone,omitzero" jsonschema:"such as Europe/Berlin; UTC without it"`
	Enabled       *bool      `json:"enabled,omitzero" jsonschema:"true opens the page to everyone who has the address; a new page is off"`
	Indexed       *bool      `json:"indexed,omitzero" jsonschema:"true lets search engines list it"`
	HideIncidents *bool      `json:"hide_incidents,omitzero"`
	Items         []pageItem `json:"items,omitzero" jsonschema:"what the page shows, in this order; the list replaces the one before"`
}

type pageItem struct {
	Kind       string   `json:"kind" jsonschema:"site, heartbeat, server, backup_job or error_project"`
	ID         string   `json:"id"`
	PublicName string   `json:"public_name,omitempty" jsonschema:"the name visitors read; without it they read the object's own name"`
	Metrics    []string `json:"metrics,omitempty" jsonschema:"a server shows at least one of cpu, memory and disk; nothing for others"`
}

// pageSettings are the fields of status.Input: a change sends all of them.
var pageSettings = []string{"slug", "title", "intro", "lang", "time_zone", "enabled", "indexed", "hide_incidents", "items"}

func saving(name, title, description string) mcp.Tool {
	return mcp.Tool{Name: name, Title: title, Description: description, Annotations: &mcp.ToolAnnotations{
		DestructiveHint: new(true), OpenWorldHint: new(true), // it overwrites settings; checks and pages reach outside
	}}
}

// saveTools create objects and change their settings (S27-TLS-5), each for a token that has its right.
func (c *caller) saveTools(s *mcp.Server, token auth.APIToken) {
	if token.Allows(workspaces.PermSitesManage) {
		add(s, saving("save_site", "Create or change a site",
			"Creates a check of a site, a port, a ping or a DNS record, or changes one; get_site shows its settings. Request headers and "+
				"a request body are set in the hub's interface only."), c.saveSite)
		add(s, saving("save_certificate", "Create or change a certificate",
			"Watches the TLS certificate of an address that is not an HTTPS site, such as a mail server, or changes how one is watched. "+
				"An HTTPS site has its certificate watched already."), c.saveCertificate)
	}
	if token.Allows(workspaces.PermHeartbeatsManage) {
		add(s, saving("save_heartbeat", "Create or change a heartbeat",
			"Creates a monitor of a scheduled job, or changes one. The address the job reports to is a secret: the heartbeat's page in "+
				"the hub shows it."), func(in heartbeatInput) (any, error) {
			return c.save("heartbeats.View", "/heartbeats", in.saved, settings(in))
		})
	}
	if token.Allows(workspaces.PermStatusManage) {
		add(s, saving("save_status_page", "Create or change a status page",
			"Creates a public status page or changes one; list_status_pages shows them. Ask before you open a page to visitors."), c.savePage)
	}
}

// settings are the fields of an input that the assistant gave, as the body of a route.
func settings(in any) object {
	var out object
	if data, err := json.Marshal(in); err != nil || json.Unmarshal(data, &out) != nil {
		panic("mcpserver: an input is no JSON object")
	}
	delete(out, "id")
	delete(out, "request_id")
	return out
}

// save creates an object, or changes the one the call names.
func (c *caller) save(kind, route string, in saved, body object) (object, error) {
	method := http.MethodPost
	if in.ID != "" {
		method, route = http.MethodPatch, route+"/"+segment(in.ID)
	} else if in.Repeat != "" {
		body["rid"] = requestID(route, in.Repeat, body)
	}
	answer, err := c.send(method, route, body)
	if err != nil {
		return nil, err
	}
	return view(kind, answer), nil
}

func (c *caller) saveSite(in siteInput) (any, error) {
	if in.ID != "" && in.URL != nil {
		if err := c.keepsBody(in.ID, *in.URL); err != nil {
			return nil, err
		}
	}
	return c.save("sites.SiteView", "/sites", in.saved, settings(in))
}

// keepsBody refuses to send the body of a site, which the assistant does not see, to another origin (S27-SEC-4). The hub
// itself refuses that for the headers.
func (c *caller) keepsBody(id, address string) error {
	site, err := c.get("/sites/"+segment(id), nil)
	if err != nil || site.text("body") == "" {
		return err
	}
	before, err := url.Parse(site.text("url"))
	if err != nil {
		return err
	}
	after, err := url.Parse(address)
	if err != nil || after.Scheme != before.Scheme || !strings.EqualFold(after.Host, before.Host) {
		return errors.New("url: the site sends a request body, which must not go to another server; change its address in the hub's interface")
	}
	return nil
}

func (c *caller) saveCertificate(in certificateInput) (any, error) {
	if in.ID != "" && (in.Host != nil || in.Port != nil) {
		return nil, errors.New("host: a certificate keeps its address; create one for the other address")
	}
	body := settings(in)
	if in.WarnDays != nil && *in.WarnDays == 0 {
		body["warn_days"] = nil
	}
	return c.save("sites.TargetView", "/ssl", saved{ID: in.ID}, body)
}

func (c *caller) savePage(in pageInput) (any, error) {
	body := object{"lang": "auto", "time_zone": "UTC", "items": []any{}}
	if in.ID != "" {
		before, err := c.statusPage(in.ID)
		if err != nil {
			return nil, err
		}
		for _, name := range pageSettings {
			body[name] = before[name]
		}
	}
	maps.Copy(body, settings(in))
	page, err := c.save("status.Page", "/status-pages", in.saved, body)
	if err != nil {
		return nil, err
	}
	return withAddress(page), nil
}

func (c *caller) statusPage(id string) (map[string]any, error) {
	overview, err := c.get("/status-pages", nil)
	if err != nil {
		return nil, err
	}
	pages, _ := overview["items"].([]any)
	for _, item := range pages {
		if page, _ := item.(map[string]any); page["id"] == id {
			return page, nil
		}
	}
	return nil, errors.New("there is no such status page (not_found)")
}

// withAddress replaces the code of a status page with its address on the hub (S27-TLS-7).
func withAddress(page object) object {
	page["address"] = "/status/" + page.text("code") + "/" + page.text("slug")
	delete(page, "code")
	return page
}
