package heartbeats

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

const columns = `id,workspace_id,name,schedule_kind,period_s,cron,time_zone,grace_s,token,muted_until_ms,group_id,
 status,status_since_ms,anchor_ms,run_started_ms,deadline_ms,last_ping_ms,last_ping_kind,last_duration_ms,created,updated`

type scanner interface{ Scan(...any) error }

func scanHeartbeat(row scanner) (Heartbeat, error) {
	var h Heartbeat
	var kind sql.NullString
	err := row.Scan(&h.ID, &h.WorkspaceID, &h.Name, &h.Kind, &h.PeriodS, &h.Cron, &h.TimeZone, &h.GraceS, &h.token,
		&h.MutedUntilMS, &h.GroupID, &h.Status, &h.StatusSinceMS, &h.AnchorMS, &h.RunStartedMS, &h.DeadlineMS, &h.LastPingMS,
		&kind, &h.LastDurationMS, &h.Created, &h.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Heartbeat{}, db.ErrNotFound
	}
	h.LastPingKind = kind.String
	return h, err
}

func readHeartbeat(ctx context.Context, q db.Querier, ws, id string) (Heartbeat, error) {
	return scanHeartbeat(q.QueryRowContext(ctx, `SELECT `+columns+` FROM heartbeats WHERE workspace_id=? AND id=?`, ws, id))
}

func nullKind(kind string) any {
	if kind == "" {
		return nil
	}
	return kind
}

func insertHeartbeat(ctx context.Context, tx *db.Tx, h Heartbeat, hash []byte) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO heartbeats (id,workspace_id,name,schedule_kind,period_s,cron,time_zone,
 grace_s,token_hash,token,muted_until_ms,group_id,status,status_since_ms,anchor_ms,rid,created,updated)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		h.ID, h.WorkspaceID, h.Name, h.Kind, h.PeriodS, h.Cron, h.TimeZone, h.GraceS, hash, h.token, h.MutedUntilMS,
		h.GroupID, h.Status, h.StatusSinceMS, h.AnchorMS, h.rid, h.Created, h.Updated)
	return err
}

func heartbeatByRID(ctx context.Context, q db.Querier, ws, rid string) (id string, err error) {
	err = q.QueryRowContext(ctx, "SELECT id FROM heartbeats WHERE workspace_id=? AND rid=?", ws, rid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", db.ErrNotFound
	}
	return id, err
}

// saveHeartbeat writes the configuration and the state of a heartbeat read in the same transaction.
func saveHeartbeat(ctx context.Context, tx *db.Tx, h Heartbeat) error {
	_, err := tx.ExecContext(ctx, `UPDATE heartbeats SET name=?,schedule_kind=?,period_s=?,cron=?,time_zone=?,grace_s=?,
 muted_until_ms=?,group_id=?,status=?,status_since_ms=?,anchor_ms=?,run_started_ms=?,deadline_ms=?,last_ping_ms=?,
 last_ping_kind=?,last_duration_ms=?,updated=? WHERE workspace_id=? AND id=?`,
		h.Name, h.Kind, h.PeriodS, h.Cron, h.TimeZone, h.GraceS, h.MutedUntilMS, h.GroupID, h.Status, h.StatusSinceMS, h.AnchorMS,
		h.RunStartedMS, h.DeadlineMS, h.LastPingMS, nullKind(h.LastPingKind), h.LastDurationMS, h.Updated,
		h.WorkspaceID, h.ID)
	return err
}

// GroupCounts counts a workspace's heartbeats per group (a groups.Counter).
func GroupCounts(ctx context.Context, q db.Querier, ws string) (map[string]int, error) {
	return groups.ScanCounts(q.QueryContext(ctx, `SELECT group_id,count(*) FROM heartbeats WHERE workspace_id=?
 AND group_id IS NOT NULL GROUP BY group_id`, ws))
}

// setGroup moves a heartbeat to a group, or out of any for nil (S17-BLK-3).
func setGroup(ctx context.Context, tx *db.Tx, ws, id string, group *string, now int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE heartbeats SET group_id=?,updated=? WHERE workspace_id=? AND id=?`, group, now, ws, id)
	return err
}

func setToken(ctx context.Context, tx *db.Tx, ws, id string, hash []byte, sealed string, now int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE heartbeats SET token_hash=?,token=?,updated=? WHERE workspace_id=? AND id=?`,
		hash, sealed, now, ws, id)
	return err
}

func deleteHeartbeat(ctx context.Context, tx *db.Tx, ws, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM heartbeats WHERE workspace_id=? AND id=?`, ws, id)
	return err
}

func countHeartbeats(ctx context.Context, q db.Querier, ws string) (int64, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM heartbeats WHERE workspace_id=?`, ws).Scan(&n)
	return n, err
}

// maxStatusLog is how many status changes of one heartbeat are kept (S10-ST-7). Whoever has the ping URL can change the
// status with every ping, and lists and status pages read the log whole.
const maxStatusLog = 10_000

func appendStatus(ctx context.Context, tx *db.Tx, id, status string, now int64) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO heartbeat_status_log (heartbeat_id,ts_ms,status) VALUES (?,?,?)
 ON CONFLICT (heartbeat_id,ts_ms) DO UPDATE SET status=excluded.status`, id, now, status); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM heartbeat_status_log WHERE heartbeat_id=?1 AND ts_ms<(
 SELECT ts_ms FROM heartbeat_status_log WHERE heartbeat_id=?1 ORDER BY ts_ms DESC LIMIT 1 OFFSET ?2)`, id, maxStatusLog-1)
	return err
}

// pingTarget is what the ping lookup learns from a token hash.
type pingTarget struct {
	id, workspace string
	hash          []byte
	active        bool
}

func lookupToken(ctx context.Context, q db.Querier, hash []byte) (pingTarget, error) {
	var t pingTarget
	var status string
	err := q.QueryRowContext(ctx, `SELECT h.id,h.workspace_id,w.status FROM heartbeats h
 JOIN workspaces w ON w.id=h.workspace_id WHERE h.token_hash=?`, hash).Scan(&t.id, &t.workspace, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return pingTarget{}, db.ErrNotFound
	}
	t.active, t.hash = status == "active", hash
	return t, err
}

// Ping is one entry of a heartbeat's ping log.
type Ping struct {
	ID         int64  `json:"id"`
	TSMS       int64  `json:"ts_ms"`
	Kind       string `json:"kind"`
	RID        string `json:"rid"`
	IP         string `json:"ip"`
	DurationMS *int64 `json:"duration_ms"`
	Body       string `json:"body"`
}

func insertPing(ctx context.Context, tx *db.Tx, id string, p Ping) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO heartbeat_pings (heartbeat_id,ts_ms,kind,rid,ip,duration_ms,body)
 VALUES (?,?,?,?,?,?,?)`, id, p.TSMS, p.Kind, p.RID, p.IP, p.DurationMS, p.Body)
	return err
}

// dropOldestPing removes a heartbeat's oldest ping when it holds more than limit (S10-RET-2).
func dropOldestPing(ctx context.Context, tx *db.Tx, id string, limit int) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM heartbeat_pings
 WHERE id=(SELECT id FROM heartbeat_pings WHERE heartbeat_id=?1 ORDER BY ts_ms, id LIMIT 1)
 AND EXISTS(SELECT 1 FROM heartbeat_pings WHERE heartbeat_id=?1 LIMIT 1 OFFSET ?2)`, id, limit)
	return err
}

// redelivered reports whether the heartbeat already holds this ping (S10-PING-5).
func redelivered(ctx context.Context, q db.Querier, id, kind, rid string, now int64) (bool, error) {
	if rid != "" {
		var found bool
		err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM heartbeat_pings WHERE heartbeat_id=? AND rid=? AND kind=?)`,
			id, rid, kind).Scan(&found)
		return found, err
	}
	var lastKind, lastRID string
	var at int64
	err := q.QueryRowContext(ctx, `SELECT kind,rid,ts_ms FROM heartbeat_pings WHERE heartbeat_id=?
 ORDER BY ts_ms DESC, id DESC LIMIT 1`, id).Scan(&lastKind, &lastRID, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && lastKind == kind && lastRID == "" && now-at < redeliveryWindow.Milliseconds(), err
}

func listPings(ctx context.Context, q db.Querier, id string, afterTS, afterID int64, limit int) ([]Ping, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,ts_ms,kind,rid,ip,duration_ms,body FROM heartbeat_pings
 WHERE heartbeat_id=? AND (ts_ms<? OR ts_ms=? AND id<?) ORDER BY ts_ms DESC, id DESC LIMIT ?`,
		id, afterTS, afterTS, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Ping
	for rows.Next() {
		var p Ping
		if err := rows.Scan(&p.ID, &p.TSMS, &p.Kind, &p.RID, &p.IP, &p.DurationMS, &p.Body); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func listHeartbeats(ctx context.Context, q db.Querier, ws, afterName, afterID string, limit int) ([]Heartbeat, error) {
	return queryHeartbeats(ctx, q, `SELECT `+columns+` FROM heartbeats WHERE workspace_id=? AND (name>? OR name=? AND id>?)
 ORDER BY name, id LIMIT ?`, ws, afterName, afterName, afterID, limit)
}

func queryHeartbeats(ctx context.Context, q db.Querier, query string, args ...any) ([]Heartbeat, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Heartbeat
	for rows.Next() {
		h, err := scanHeartbeat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// statusLogs returns, per heartbeat, its last status entry before from and every later one, oldest first.
func statusLogs(ctx context.Context, q db.Querier, ids []string, from int64) (map[string][]statusSpan, error) {
	out := make(map[string][]statusSpan, len(ids))
	for _, id := range ids {
		spans, err := statusLog(ctx, q, id, from)
		if err != nil {
			return nil, err
		}
		out[id] = spans
	}
	return out, nil
}

func statusLog(ctx context.Context, q db.Querier, id string, from int64) ([]statusSpan, error) {
	rows, err := q.QueryContext(ctx, `SELECT ts_ms,status FROM (
 SELECT ts_ms,status FROM (SELECT ts_ms,status FROM heartbeat_status_log WHERE heartbeat_id=? AND ts_ms<? ORDER BY ts_ms DESC LIMIT 1)
 UNION ALL SELECT ts_ms,status FROM heartbeat_status_log WHERE heartbeat_id=? AND ts_ms>=?) ORDER BY ts_ms`,
		id, from, id, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var spans []statusSpan
	for rows.Next() {
		var s statusSpan
		if err := rows.Scan(&s.TSMS, &s.Status); err != nil {
			return nil, err
		}
		spans = append(spans, s)
	}
	return spans, rows.Err()
}

type overdueItem struct{ id, workspace string }

// overdue lists heartbeats of active workspaces whose deadline has passed and whose restart grace, their own grace
// but at most maxGrace seconds, has ended (S10-ST-4). The grace filter runs before the row limit, so heartbeats still
// in their grace never hide expired ones.
func overdue(ctx context.Context, q db.Querier, now, started, maxGrace int64) ([]overdueItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT h.id,h.workspace_id FROM heartbeats h
 JOIN workspaces w ON w.id=h.workspace_id AND w.status='active'
 WHERE h.deadline_ms IS NOT NULL AND h.deadline_ms<=? AND ?+min(h.grace_s,?)*1000<=?
 ORDER BY h.deadline_ms LIMIT 1000`, now, started, maxGrace, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []overdueItem
	for rows.Next() {
		var item overdueItem
		if err := rows.Scan(&item.id, &item.workspace); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func mutedUntil(ctx context.Context, q db.Querier, id string) (*int64, error) {
	var stamp *int64
	err := q.QueryRowContext(ctx, `SELECT muted_until_ms FROM heartbeats WHERE id=?`, id).Scan(&stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, db.ErrNotFound
	}
	return stamp, err
}

func exists(ctx context.Context, q db.Querier, ws, id string) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM heartbeats WHERE workspace_id=? AND id=?)`, ws, id).Scan(&found)
	return found, err
}

func statusCounts(ctx context.Context, q db.Querier, ws string) (map[string]int, error) {
	rows, err := q.QueryContext(ctx, `SELECT status,count(*) FROM heartbeats WHERE workspace_id=? GROUP BY status`, ws)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

// workspaceHeartbeats lists the heartbeats a workspace status change rearms.
func workspaceHeartbeats(ctx context.Context, q db.Querier, ws string) ([]Heartbeat, error) {
	return queryHeartbeats(ctx, q, `SELECT `+columns+` FROM heartbeats WHERE workspace_id=? AND status IN ('new','up')`, ws)
}

const (
	prunePings = `DELETE FROM heartbeat_pings WHERE id IN (
 SELECT id FROM heartbeat_pings WHERE heartbeat_id=? AND ts_ms<? ORDER BY ts_ms LIMIT ?)`
	// The last entry before the cutoff holds the status in force at the cutoff, so it stays.
	pruneLog = `DELETE FROM heartbeat_status_log WHERE heartbeat_id=?1 AND ts_ms IN (
 SELECT ts_ms FROM heartbeat_status_log WHERE heartbeat_id=?1 AND ts_ms<(
  SELECT MAX(ts_ms) FROM heartbeat_status_log WHERE heartbeat_id=?1 AND ts_ms<?2
 ) ORDER BY ts_ms LIMIT ?3)`
	purgePings = `DELETE FROM heartbeat_pings WHERE id IN (SELECT id FROM heartbeat_pings WHERE heartbeat_id=? LIMIT ?)`
)

func heartbeatIDs(ctx context.Context, q db.Querier, ws string) ([]string, error) {
	query, args := `SELECT id FROM heartbeats ORDER BY id`, []any{}
	if ws != "" {
		query, args = `SELECT id FROM heartbeats WHERE workspace_id=? ORDER BY id`, []any{ws}
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func purgeDue(ctx context.Context, q db.Querier, ws string, now int64) (bool, error) {
	var due bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces
 WHERE id=? AND status='deleted' AND purged_ms IS NULL AND purge_at<=?)`, ws, now).Scan(&due)
	return due, err
}

func (s *Service) deleteChunks(ctx context.Context, query string, args ...any) error {
	args = append(args, chunk)
	for {
		var deleted int64
		err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
			result, err := tx.ExecContext(ctx, query, args...)
			if err != nil {
				return err
			}
			deleted, err = result.RowsAffected()
			return err
		})
		if err != nil || deleted < chunk {
			return err
		}
	}
}

// WindowObjects lists a workspace's heartbeat monitors for maintenance windows (a windows.Lister).
func WindowObjects(ctx context.Context, q db.Querier, ws string) ([]windows.Item, error) {
	return windows.ScanItems(q.QueryContext(ctx, "SELECT id,name,group_id FROM heartbeats WHERE workspace_id=?", ws))
}
