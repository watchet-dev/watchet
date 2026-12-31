// Package sites manages HTTP, TCP, ping and DNS monitors and certificate targets.
package sites

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

// Site combines monitor configuration with its persisted check state.
type Site struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Type               string `json:"type"`
	Host               string `json:"host"`
	Port               *int   `json:"port"`
	URL                string `json:"url"`
	Method             string `json:"method"`
	Body               string `json:"body"` // plain text; a stored site has it in bodyEnvelope
	bodyEnvelope       string
	headerEnvelope     string
	rid                *string           // of the request that creates the site, not read back
	DNSType            string            `json:"dns_type"`
	DNSMode            string            `json:"dns_mode"`
	DNSRecords         []string          `json:"dns_records"`
	DNSServer          string            `json:"dns_server"`
	Tags               []string          `json:"tags"`
	IntervalS          int               `json:"interval_s"`
	TimeoutMS          int               `json:"timeout_ms"`
	ExpectedStatus     string            `json:"expected_status"`
	Keyword            string            `json:"keyword"`
	KeywordMode        string            `json:"keyword_mode"`
	Conditions         []probe.Condition `json:"conditions"`
	FollowRedirects    bool              `json:"follow_redirects"`
	InsecureTLS        bool              `json:"tls_skip_verify"`
	FailThreshold      int               `json:"fail_threshold"`
	LatencyThresholdMS int               `json:"latency_threshold_ms"`
	CheckSSL           bool              `json:"check_ssl"`
	CheckDomain        bool              `json:"check_domain"`
	Paused             bool              `json:"paused"`
	MutedUntilMS       *int64            `json:"muted_until_ms"`
	GroupID            *string           `json:"group_id"`
	SSLTargetID        *string           `json:"ssl_target_id"`
	ConfigRev          int64             `json:"-"`
	Created            int64             `json:"created"`
	Updated            int64             `json:"updated"`
	State
}

// State is the last committed observation and transition state of a site.
type State struct {
	Status           string `json:"status"`
	StatusSinceMS    int64  `json:"status_since_ms"`
	ConsecutiveFails int    `json:"-"`
	ConsecutiveSlow  int    `json:"-"`
	LastCheckMS      *int64 `json:"last_check_ms"`
	LastLatencyMS    *int64 `json:"last_latency_ms"`
	LastOK           *bool  `json:"last_ok"`
	LastStatusCode   *int   `json:"last_status_code"`
	LastError        string `json:"last_error"`
	LastCountedMS    *int64 `json:"-"`
}

// SSLTarget holds the settings and last observation for a TLS origin.
type SSLTarget struct {
	ID                   string   `json:"id"`
	Host                 string   `json:"host"`
	Port                 int      `json:"port"`
	Enabled              bool     `json:"enabled"`
	AutoCreated          bool     `json:"auto_created"`
	Rev                  int64    `json:"-"`
	Created              int64    `json:"created"`
	Updated              int64    `json:"updated"`
	MutedUntilMS         *int64   `json:"muted_until_ms"`
	GroupID              *string  `json:"group_id"`
	ConsecutiveConnFails int      `json:"-"`
	Issuer               string   `json:"issuer"`
	Subject              string   `json:"subject"`
	Serial               string   `json:"serial"`
	Error                string   `json:"error"`
	SANs                 []string `json:"sans"`
	NotBeforeMS          *int64   `json:"not_before_ms"`
	NotAfterMS           *int64   `json:"not_after_ms"`
	ChainValid           *bool    `json:"chain_valid"`
	HostnameOK           *bool    `json:"hostname_ok"`
	LastCheckedMS        *int64   `json:"last_checked_ms"`
	LastOKMS             *int64   `json:"last_ok_ms"`
	WarnDays             *int     `json:"warn_days"` // its own expiry threshold, nil for the common one (S23-WRN-1)
	CheckDomain          bool     `json:"check_domain"`
	DomainOn             bool     `json:"domain_on"`
	Domain               string   `json:"domain"`
	DomainExpiresMS      *int64   `json:"domain_expires_ms"`
	DomainError          string   `json:"domain_error"`
	DomainCheckedMS      *int64   `json:"domain_checked_ms"`
}

// Check is a single stored HTTP observation.
type Check struct {
	TSMS, LatencyMS                int64
	Trigger, IntervalS, StatusCode int
	OK                             bool
	Error                          string
}

// StatusRow marks the start of a site status.
type StatusRow struct {
	TSMS   int64
	Status string
}

// Hour is the persisted summary of a site's checks and status durations.
type Hour struct {
	TS                       int64
	Checks, Fails            int
	AvgMS, P95MS, MaxMS      int64
	DownS, PausedS, UnknownS int64
	MaintS                   int64 // down inside a maintenance window, not part of DownS (S20-UP-1)
	Hist                     []byte
}

func insertSite(ctx context.Context, tx *db.Tx, ws string, s Site) error {
	tags, err := json.Marshal(append([]string{}, s.Tags...))
	if err != nil {
		return err
	}
	records, err := json.Marshal(append([]string{}, s.DNSRecords...))
	if err != nil {
		return err
	}
	conditions, err := encodeConditions(s.Conditions)
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT INTO sites (id,workspace_id,type,host,port,name,url,method,body_sealed,headers,tags,
 interval_s,timeout_ms,expected_status,keyword,keyword_mode,follow_redirects,tls_skip_verify,fail_threshold,
 latency_threshold_ms,check_ssl,check_domain,muted_until_ms,group_id,dns_type,dns_mode,dns_records,dns_server,conditions,rid,created,updated)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID, ws, s.Type, s.Host, s.Port, s.Name, s.URL, s.Method, s.bodyEnvelope, s.headerEnvelope, string(tags), s.IntervalS,
		s.TimeoutMS, s.ExpectedStatus, s.Keyword, s.KeywordMode, s.FollowRedirects, s.InsecureTLS, s.FailThreshold,
		s.LatencyThresholdMS, s.CheckSSL, s.CheckDomain, s.MutedUntilMS, s.GroupID, s.DNSType, s.DNSMode, string(records),
		s.DNSServer, conditions, s.rid, now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO site_state (site_id,status,status_since_ms)
 SELECT id,'unknown',? FROM sites WHERE workspace_id=? AND id=?`, now, ws, s.ID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO site_status_log (site_id,ts_ms,status)
 SELECT id,?,'unknown' FROM sites WHERE workspace_id=? AND id=?`, now, ws, s.ID)
	return err
}

const siteSelect = `SELECT s.id,s.name,s.type,s.host,s.port,s.url,s.method,s.body_sealed,s.headers,s.tags,s.interval_s,
 s.timeout_ms,s.expected_status,s.keyword,s.keyword_mode,s.follow_redirects,s.tls_skip_verify,s.fail_threshold,
 s.latency_threshold_ms,s.check_ssl,s.check_domain,s.paused,s.muted_until_ms,s.group_id,l.ssl_target_id,s.config_rev,s.created,
 s.updated,s.dns_type,s.dns_mode,s.dns_records,s.dns_server,s.conditions,
 st.status,st.status_since_ms,st.consecutive_fails,st.consecutive_slow,st.last_check_ms,st.last_latency_ms,
 st.last_ok,st.last_status_code,st.last_error,st.last_counted_ms
 FROM sites s JOIN site_state st ON st.site_id=s.id
 LEFT JOIN ssl_target_sites l ON l.site_id=s.id
 WHERE s.workspace_id=?`

func readSite(ctx context.Context, q db.Querier, ws, id string) (Site, error) {
	return scanSite(q.QueryRowContext(ctx, siteSelect+" AND s.id=?", ws, id))
}

func siteByRID(ctx context.Context, q db.Querier, ws, rid string) (Site, error) {
	return scanSite(q.QueryRowContext(ctx, siteSelect+" AND s.rid=?", ws, rid))
}

type scanner interface{ Scan(...any) error }

func scanSite(row scanner) (s Site, err error) {
	var tags, records, conditions string
	err = row.Scan(&s.ID, &s.Name, &s.Type, &s.Host, &s.Port, &s.URL, &s.Method, &s.bodyEnvelope, &s.headerEnvelope, &tags,
		&s.IntervalS, &s.TimeoutMS, &s.ExpectedStatus, &s.Keyword, &s.KeywordMode, &s.FollowRedirects, &s.InsecureTLS,
		&s.FailThreshold, &s.LatencyThresholdMS, &s.CheckSSL, &s.CheckDomain, &s.Paused, &s.MutedUntilMS, &s.GroupID,
		&s.SSLTargetID, &s.ConfigRev, &s.Created, &s.Updated, &s.DNSType, &s.DNSMode, &records, &s.DNSServer,
		&conditions, &s.Status, &s.StatusSinceMS, &s.ConsecutiveFails, &s.ConsecutiveSlow, &s.LastCheckMS, &s.LastLatencyMS, &s.LastOK, &s.LastStatusCode, &s.LastError, &s.LastCountedMS)
	if err != nil {
		return Site{}, notFound(err)
	}
	return s, errors.Join(json.Unmarshal([]byte(tags), &s.Tags), json.Unmarshal([]byte(records), &s.DNSRecords),
		json.Unmarshal([]byte(conditions), &s.Conditions))
}

func insertTarget(ctx context.Context, tx *db.Tx, ws string, t SSLTarget) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO ssl_targets
 (id,workspace_id,host,port,enabled,auto_created,check_domain,muted_until_ms,group_id,created,updated)
 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, ws, t.Host, t.Port, t.Enabled, t.AutoCreated, t.CheckDomain && !t.AutoCreated, t.MutedUntilMS, t.GroupID, now, now)
	return err
}

// domainOnColumn is the effective domain switch of a target (S12-CFG-1): its own or a linked site's.
const domainOnColumn = `(ssl_targets.check_domain=1 OR EXISTS(SELECT 1 FROM ssl_target_sites dl
 JOIN sites ds ON ds.id=dl.site_id WHERE dl.ssl_target_id=ssl_targets.id AND ds.check_domain=1))`

// groupColumn is a target's group: its own, or for an automatic target the group all its linked sites share
// (S17-ITM-2).
const groupColumn = `CASE WHEN ssl_targets.auto_created=0 THEN ssl_targets.group_id ELSE (SELECT CASE
 WHEN count(*)=count(gs.group_id) AND count(DISTINCT gs.group_id)=1 THEN max(gs.group_id) END
 FROM ssl_target_sites gl JOIN sites gs ON gs.id=gl.site_id WHERE gl.ssl_target_id=ssl_targets.id) END`

const targetSelect = `SELECT id,host,port,enabled,auto_created,rev,created,updated,muted_until_ms,` + groupColumn + `,
 consecutive_conn_fails,issuer,subject,serial,error,sans,not_before_ms,not_after_ms,chain_valid,hostname_ok,
 last_checked_ms,last_ok_ms,check_domain,` + domainOnColumn + `,domain,domain_expires_ms,domain_error,
 domain_checked_ms FROM ssl_targets WHERE workspace_id=?`

func readTarget(ctx context.Context, q db.Querier, ws, id string) (SSLTarget, error) {
	t, err := scanTarget(q.QueryRowContext(ctx, targetSelect+" AND id=?", ws, id))
	if err != nil {
		return SSLTarget{}, err
	}
	targets := []SSLTarget{t}
	err = readWarnDays(ctx, q, ws, targets)
	return targets[0], err
}

// readWarnDays fills the warning days of targets from the overrides of the ssl_expiry rule (S23-WRN-2). The rules API
// takes any number there: one below a day means none, a longer time than the setting allows counts as its maximum.
func readWarnDays(ctx context.Context, q db.Querier, ws string, targets []SSLTarget) error {
	own, err := alerting.Thresholds(ctx, q, ws, sslExpiry)
	for i := range targets {
		if days := int(min(own[targets[i].ID], maxWarnDays)); days > 0 {
			targets[i].WarnDays = &days
		}
	}
	return err
}

func scanTarget(row scanner) (t SSLTarget, err error) {
	var sans string
	err = row.Scan(&t.ID, &t.Host, &t.Port, &t.Enabled, &t.AutoCreated, &t.Rev, &t.Created, &t.Updated,
		&t.MutedUntilMS, &t.GroupID, &t.ConsecutiveConnFails, &t.Issuer, &t.Subject, &t.Serial, &t.Error, &sans,
		&t.NotBeforeMS, &t.NotAfterMS, &t.ChainValid, &t.HostnameOK, &t.LastCheckedMS, &t.LastOKMS,
		&t.CheckDomain, &t.DomainOn, &t.Domain, &t.DomainExpiresMS, &t.DomainError, &t.DomainCheckedMS)
	if err != nil {
		return SSLTarget{}, notFound(err)
	}
	err = json.Unmarshal([]byte(sans), &t.SANs)
	return t, err
}

func insertLink(ctx context.Context, tx *db.Tx, ws, targetID, siteID string) error {
	return affected(tx.ExecContext(ctx, `INSERT INTO ssl_target_sites (ssl_target_id,site_id)
 SELECT t.id,s.id FROM ssl_targets t JOIN sites s ON s.workspace_id=t.workspace_id
 WHERE t.workspace_id=? AND t.id=? AND s.id=?`, ws, targetID, siteID))
}

// checkColumns and hourColumns are what insertCheck and putHour write besides site_id.
const (
	checkColumns = "ts_ms,trigger,interval_s,ok,status_code,latency_ms,error"
	hourColumns  = "ts,checks,fails,avg_ms,p95_ms,max_ms,down_s,paused_s,unknown_s,maint_s,hist"
)

func insertCheck(ctx context.Context, tx *db.Tx, ws, id string, row Check) error {
	return affected(tx.ExecContext(ctx, `INSERT INTO site_checks (site_id,`+checkColumns+`)
 SELECT id,?,?,?,?,?,?,? FROM sites WHERE workspace_id=? AND id=?`,
		row.TSMS, row.Trigger, row.IntervalS, row.OK, row.StatusCode, row.LatencyMS, row.Error, ws, id))
}

func putHour(ctx context.Context, tx *db.Tx, ws, id string, row Hour) error {
	return affected(tx.ExecContext(ctx, `INSERT OR REPLACE INTO site_checks_1h (site_id,`+hourColumns+`)
 SELECT id,?,?,?,?,?,?,?,?,?,?,? FROM sites WHERE workspace_id=? AND id=?`,
		row.TS, row.Checks, row.Fails, row.AvgMS, row.P95MS, row.MaxMS, row.DownS, row.PausedS, row.UnknownS, row.MaintS, row.Hist, ws, id))
}

const checkSelect = `SELECT c.ts_ms,c.trigger,c.interval_s,c.ok,c.status_code,c.latency_ms,c.error
 FROM site_checks c JOIN sites s ON s.id=c.site_id
 WHERE s.workspace_id=? AND c.site_id=?`

func scanCheck(row scanner) (c Check, err error) {
	err = row.Scan(&c.TSMS, &c.Trigger, &c.IntervalS, &c.OK, &c.StatusCode, &c.LatencyMS, &c.Error)
	return c, err
}

func readChecks(ctx context.Context, q db.Querier, ws, id string, from, to int64) ([]Check, error) {
	return collect(ctx, q, checkSelect+" AND c.ts_ms>=? AND c.ts_ms<? ORDER BY c.ts_ms", scanCheck, ws, id, from, to)
}

func readStatuses(ctx context.Context, q db.Querier, ws, id string, from, to int64) ([]StatusRow, error) {
	return collect(ctx, q, `SELECT l.ts_ms,l.status FROM site_status_log l JOIN sites s ON s.id=l.site_id
 WHERE s.workspace_id=? AND l.site_id=? AND l.ts_ms>=? AND l.ts_ms<? ORDER BY l.ts_ms`,
		func(row scanner) (r StatusRow, err error) {
			err = row.Scan(&r.TSMS, &r.Status)
			return r, err
		}, ws, id, from, to)
}

func readHours(ctx context.Context, q db.Querier, ws, id string, from, to int64) ([]Hour, error) {
	return collect(ctx, q, `SELECT h.ts,h.checks,h.fails,h.avg_ms,h.p95_ms,h.max_ms,h.down_s,h.paused_s,h.unknown_s,h.hist
 FROM site_checks_1h h JOIN sites s ON s.id=h.site_id
 WHERE s.workspace_id=? AND h.site_id=? AND h.ts>=? AND h.ts<? ORDER BY h.ts`,
		func(row scanner) (h Hour, err error) {
			err = row.Scan(&h.TS, &h.Checks, &h.Fails, &h.AvgMS, &h.P95MS, &h.MaxMS, &h.DownS, &h.PausedS, &h.UnknownS, &h.Hist)
			return h, err
		}, ws, id, from, to)
}

func collect[T any](ctx context.Context, q db.Querier, query string, scan func(scanner) (T, error), args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func affected(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}
