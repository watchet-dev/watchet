// Package servers manages agent identity within a workspace.
package servers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// Server contains the public fields of a server.
type Server struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Tags            []string        `json:"tags"`
	MutedUntilMS    *int64          `json:"muted_until_ms"`
	GroupID         *string         `json:"group_id"`
	Connected       bool            `json:"connected"`
	ConnectedMS     *int64          `json:"connected_ms"`
	LastSeenMS      *int64          `json:"last_seen_ms"`
	ReleaseVersion  string          `json:"release_version"`
	AgentVersion    string          `json:"agent_version"`
	Outdated        bool            `json:"outdated"`
	UpdateAvailable bool            `json:"update_available"`
	UpdateCmd       string          `json:"update_cmd"`
	HostInfo        json.RawMessage `json:"host_info"`
	Capabilities    []string        `json:"capabilities"`
	TokenPrefix     string          `json:"token_prefix"`
	TokenShared     bool            `json:"token_shared"`
	Enrolled        bool            `json:"enrolled"`
	EnrollPending   bool            `json:"enroll_pending"`
	EnrollExpiresMS *int64          `json:"enroll_expires_ms"`
	Created         int64           `json:"created"`
	Updated         int64           `json:"updated"`
	Fields          map[string]any  `json:"-"`
}

func insertServer(ctx context.Context, tx *db.Tx, ws, id, name, tags string, group, rid *string, code [32]byte, expiry int64) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `INSERT INTO servers(id,workspace_id,name,tags,group_id,rid,enroll_code_hash,enroll_expires_ms,created,updated)
 VALUES (?,?,?,?,?,?,?,?,?,?)`, id, ws, name, tags, group, rid, code[:], expiry, now, now)
	return err
}

func serverByRID(ctx context.Context, q db.Querier, ws, rid string) (id string, err error) {
	err = q.QueryRowContext(ctx, "SELECT id FROM servers WHERE workspace_id=? AND rid=?", ws, rid).Scan(&id)
	return id, notFound(err)
}

// renewCode gives a server that never had an agent another enrollment code; false when one has enrolled or its token
// was rotated since.
func renewCode(ctx context.Context, tx *db.Tx, ws, id string, code [32]byte, expiry int64) (bool, error) {
	result, err := tx.ExecContext(ctx, `UPDATE servers SET enroll_code_hash=?,enroll_expires_ms=?,updated=?
 WHERE workspace_id=? AND id=? AND token_gen=0`, code[:], expiry, tx.Now().UnixMilli(), ws, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

// GroupCounts counts a workspace's servers per group (a groups.Counter).
func GroupCounts(ctx context.Context, q db.Querier, ws string) (map[string]int, error) {
	return groups.ScanCounts(q.QueryContext(ctx, `SELECT group_id,count(*) FROM servers WHERE workspace_id=? AND group_id IS NOT NULL
 GROUP BY group_id`, ws))
}

// setGroup moves a server to a group, or out of any for nil (S17-BLK-3).
func setGroup(ctx context.Context, tx *db.Tx, ws, id string, group *string) error {
	return affected(tx.ExecContext(ctx, `UPDATE servers SET group_id=?,updated=? WHERE workspace_id=? AND id=?`,
		group, tx.Now().UnixMilli(), ws, id))
}

const serverColumns = `SELECT id,name,tags,muted_until_ms,group_id,connected,connected_ms,last_seen_ms,agent_version,
 host_info,capabilities,token_prefix,enroll_expires_ms,created,updated`

func serverSelect(columns []string) string {
	if len(columns) == 0 {
		return serverColumns
	}
	quoted := make([]string, len(columns))
	for i, column := range columns {
		quoted[i] = `"` + column + `"`
	}
	return serverColumns + ", " + strings.Join(quoted, ", ")
}

func readServer(ctx context.Context, q db.Querier, ws, id string, columns []string) (Server, error) {
	row := q.QueryRowContext(ctx, serverSelect(columns)+" FROM servers WHERE workspace_id=? AND id=?", ws, id)
	return scanServer(row, columns)
}

func scanServer(row interface{ Scan(...any) error }, columns []string) (Server, error) {
	s := Server{Fields: make(map[string]any, len(columns))}
	var tags, capabilities, host string
	args := []any{
		&s.ID, &s.Name, &tags, &s.MutedUntilMS, &s.GroupID, &s.Connected, &s.ConnectedMS, &s.LastSeenMS, &s.AgentVersion,
		&host, &capabilities, &s.TokenPrefix, &s.EnrollExpiresMS, &s.Created, &s.Updated,
	}
	values := make([]any, len(columns))
	for i := range columns {
		args = append(args, &values[i])
	}
	err := row.Scan(args...)
	if errors.Is(err, sql.ErrNoRows) {
		return Server{}, db.ErrNotFound
	}
	if err != nil {
		return Server{}, err
	}
	for i, column := range columns {
		s.Fields[column] = values[i]
	}
	s.HostInfo = json.RawMessage(host)
	s.Enrolled = s.TokenPrefix != ""
	if err := json.Unmarshal([]byte(tags), &s.Tags); err != nil {
		return Server{}, err
	}
	if err := json.Unmarshal([]byte(capabilities), &s.Capabilities); err != nil {
		return Server{}, err
	}
	return s, nil
}

func listServers(ctx context.Context, q db.Querier, ws, search, name, id string, limit int, columns []string) ([]Server, error) {
	query := serverSelect(columns) + " FROM servers WHERE workspace_id=? AND (name,id)>(?,?) ORDER BY name,id"
	rows, err := q.QueryContext(ctx, query, ws, name, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	search = strings.ToLower(search)
	items := make([]Server, 0, limit)
	for len(items) < limit && rows.Next() {
		item, err := scanServer(rows, columns)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(strings.ToLower(item.Name), search) {
			var info struct{ Hostname string }
			if err := json.Unmarshal(item.HostInfo, &info); err != nil {
				return nil, err
			}
			if !strings.Contains(strings.ToLower(info.Hostname), search) {
				continue
			}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func deleteServer(ctx context.Context, tx *db.Tx, ws, id string) error {
	return affected(tx.ExecContext(ctx, "DELETE FROM servers WHERE workspace_id=? AND id=?", ws, id))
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

func countServers(ctx context.Context, q db.Querier, ws string) (int64, error) {
	var count int64
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM servers WHERE workspace_id=?", ws).Scan(&count)
	return count, err
}

func findEnrollment(ctx context.Context, q db.Querier, hash [32]byte) (string, string, error) {
	var ws, id string
	err := q.QueryRowContext(ctx, "SELECT workspace_id,id FROM servers WHERE enroll_code_hash=?", hash[:]).Scan(&ws, &id)
	return ws, id, notFound(err)
}

func consumeEnrollment(ctx context.Context, tx *db.Tx, ws, id string, code, token [32]byte, prefix string) (int64, error) {
	now := tx.Now().UnixMilli()
	var gen int64
	err := tx.QueryRowContext(ctx, `UPDATE servers SET token_hash=?,token_prefix=?,token_gen=token_gen+1,
 enroll_code_hash=NULL,enroll_expires_ms=NULL,enrolled_ms=?,updated=?
 WHERE workspace_id=? AND id=? AND enroll_code_hash=? AND enroll_expires_ms>?
 AND EXISTS(SELECT 1 FROM workspaces WHERE id=? AND status='active') RETURNING token_gen`,
		token[:], prefix, now, now, ws, id, code[:], now, ws).Scan(&gen)
	return gen, notFound(err)
}

func rotateServer(ctx context.Context, tx *db.Tx, ws, id string, code [32]byte, expiry int64) (int64, error) {
	var gen int64
	err := tx.QueryRowContext(ctx, `UPDATE servers SET token_hash=NULL,token_prefix='',token_gen=token_gen+1,
 connected=0,session_id=NULL,enroll_code_hash=?,enroll_expires_ms=?,updated=?
 WHERE workspace_id=? AND id=? RETURNING token_gen`, code[:], expiry, tx.Now().UnixMilli(), ws, id).Scan(&gen)
	return gen, notFound(err)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}

// Scope discovers the owning workspace for a globally unique server id.
func Scope(ctx context.Context, q db.Querier, id string) (string, error) {
	var ws string
	err := q.QueryRowContext(ctx, "SELECT workspace_id FROM servers WHERE id=?", id).Scan(&ws)
	return ws, notFound(err)
}

// IDs returns the server IDs in a workspace.
func IDs(ctx context.Context, q db.Querier, ws string) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT id FROM servers WHERE workspace_id=? ORDER BY id", ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func serverExists(ctx context.Context, q db.Querier, ws, id string) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM servers WHERE workspace_id=? AND id=?)", ws, id).Scan(&found)
	return found, err
}

func readMute(ctx context.Context, q db.Querier, ws, id string) (*int64, error) {
	var stamp *int64
	err := q.QueryRowContext(ctx, "SELECT muted_until_ms FROM servers WHERE workspace_id=? AND id=?", ws, id).Scan(&stamp)
	return stamp, notFound(err)
}

func resetRestoredServers(ctx context.Context, tx *db.Tx) (int64, error) {
	result, err := tx.ExecContext(ctx, "UPDATE servers SET enroll_code_hash=NULL,enroll_expires_ms=NULL,connected=0,session_id=NULL WHERE enroll_code_hash IS NOT NULL")
	if err != nil {
		return 0, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE servers SET connected=0,session_id=NULL WHERE connected<>0 OR session_id IS NOT NULL")
	return count, err
}

func checkColumns(ctx context.Context, q db.Querier, columns []string) error {
	for _, column := range columns {
		var found bool
		if err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('servers') WHERE name=?)", column).Scan(&found); err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("registered server column %q is missing", column)
		}
	}
	return nil
}

func updateFields(ctx context.Context, tx *db.Tx, ws, id string, keys []string, values []any) error {
	assignments := make([]string, 0, len(keys)+1)
	for _, key := range keys {
		assignments = append(assignments, `"`+key+`"=?`)
	}
	assignments = append(assignments, "updated=?")
	args := append(values, tx.Now().UnixMilli(), ws, id)
	return affected(tx.ExecContext(ctx, "UPDATE servers SET "+strings.Join(assignments, ", ")+" WHERE workspace_id=? AND id=?", args...))
}

// WindowObjects lists a workspace's servers for maintenance windows (a windows.Lister).
func WindowObjects(ctx context.Context, q db.Querier, ws string) ([]windows.Item, error) {
	return windows.ScanItems(q.QueryContext(ctx, "SELECT id,name,group_id FROM servers WHERE workspace_id=?", ws))
}
