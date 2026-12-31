// Package gateway manages the hub side of the agent link.
package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/servers"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// Peer is the identity established by authenticating a server's bearer token.
type Peer struct {
	WorkspaceID string
	ServerID    string
	TokenGen    int64
}

type commandRow = servers.Command

const commandColumns = `SELECT c.id,c.name,c.args,c.state,c.timeout_s,c.redeliver,c.until_ms,c.result,
 c.error,c.created,c.sent_ms,c.acked_ms,c.last_progress_ms,c.finished_ms
 FROM agent_commands c JOIN servers s ON s.id=c.server_id WHERE s.workspace_id=? AND s.id=?`

func scanCommand(row interface{ Scan(...any) error }) (commandRow, error) {
	var c commandRow
	var args string
	var result *string
	err := row.Scan(&c.ID, &c.Name, &args, &c.State, &c.TimeoutS, &c.Redeliver, &c.UntilMS, &result, &c.Error, &c.Created,
		&c.SentMS, &c.AckedMS, &c.LastProgressMS, &c.FinishedMS)
	if errors.Is(err, sql.ErrNoRows) {
		return c, db.ErrNotFound
	}
	c.Args = json.RawMessage(args)
	if result != nil {
		c.Result = json.RawMessage(*result)
	}
	return c, err
}

func insertCommand(ctx context.Context, tx *db.Tx, peer Peer, c commandRow) error {
	return commandAffected(tx.ExecContext(ctx, `INSERT INTO agent_commands(id,server_id,name,args,state,timeout_s,redeliver,until_ms,created)
 SELECT ?,id,?,?,'pending',?,?,?,? FROM servers WHERE workspace_id=? AND id=?`,
		c.ID, c.Name, string(c.Args), c.TimeoutS, c.Redeliver, c.UntilMS, tx.Now().UnixMilli(), peer.WorkspaceID, peer.ServerID))
}

func getCommand(ctx context.Context, q db.Querier, peer Peer, id string) (commandRow, error) {
	return scanCommand(q.QueryRowContext(ctx, commandColumns+" AND c.id=?", peer.WorkspaceID, peer.ServerID, id))
}

// GetCommand reads one command scoped to its workspace and server.
func (g *Gateway) GetCommand(ctx context.Context, q db.Querier, workspace, server, id string) (servers.Command, error) {
	return getCommand(ctx, q, Peer{WorkspaceID: workspace, ServerID: server}, id)
}

// ActiveCommandIDs finds unsettled commands in the given workspace.
func (*Gateway) ActiveCommandIDs(ctx context.Context, q db.Querier, workspace string, ids []string) (map[string]bool, error) {
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT c.id FROM agent_commands c JOIN servers s ON s.id=c.server_id
WHERE s.workspace_id=? AND c.state IN ('pending','sent','acked') AND c.id IN (SELECT value FROM json_each(?))`, workspace, string(data))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	active := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		active[id] = true
	}
	return active, rows.Err()
}

// ListCommands reads the newest commands for a server, optionally filtered by state and name. A result over 4 KiB is
// replaced by its size: 200 full ones, up to 64 KiB each, would not fit the hub's memory. Reading one command gives its
// whole result.
func (g *Gateway) ListCommands(ctx context.Context, workspace, server string, filter servers.CommandFilter, before int64, beforeID string, limit int) ([]servers.Command, error) {
	query := strings.Replace(commandColumns, "c.result,",
		`iif(length(c.result)>4096, json_object('omitted_bytes', length(c.result)), c.result),`, 1)
	args := []any{workspace, server}
	if filter.State != "" {
		query += " AND c.state=?"
		args = append(args, filter.State)
	}
	if filter.Name != "" {
		query += " AND c.name=?"
		args = append(args, filter.Name)
	}
	if beforeID != "" {
		query += " AND (c.created,c.id)<(?,?)"
		args = append(args, before, beforeID)
	}
	query += " ORDER BY c.created DESC,c.id DESC LIMIT ?"
	return readCommands(ctx, g.db.Reader(), query, append(args, limit)...)
}

func deliverableCommands(ctx context.Context, q db.Querier, peer Peer, now int64) ([]commandRow, error) {
	return readCommands(ctx, q, commandColumns+` AND (c.state='pending' OR c.state='sent' AND c.redeliver=1)
 AND (c.until_ms IS NULL OR c.until_ms>?) ORDER BY c.created,c.id`, peer.WorkspaceID, peer.ServerID, now)
}

func readCommands(ctx context.Context, q db.Querier, query string, args ...any) ([]commandRow, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []commandRow
	for rows.Next() {
		c, err := scanCommand(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

const owningServer = ` AND server_id IN (SELECT id FROM servers WHERE workspace_id=? AND id=?)`

func ackCommand(ctx context.Context, tx *db.Tx, peer Peer, id string, now int64) error {
	return commandAffected(tx.ExecContext(ctx, `UPDATE agent_commands SET state='acked',acked_ms=?
 WHERE id=? AND state IN ('pending','sent')`+owningServer, now, id, peer.WorkspaceID, peer.ServerID))
}

func commandAffected(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return db.ErrNotFound
	}
	return err
}

func peerByToken(ctx context.Context, q db.Querier, hash [32]byte) (Peer, error) {
	var p Peer
	err := q.QueryRowContext(ctx, "SELECT workspace_id,id,token_gen FROM servers WHERE token_hash=?", hash[:]).Scan(&p.WorkspaceID, &p.ServerID, &p.TokenGen)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return p, err
}

func peerStatus(ctx context.Context, q db.Querier, p Peer) (int64, workspaces.Status, error) {
	var gen int64
	var status workspaces.Status
	err := q.QueryRowContext(ctx, `SELECT s.token_gen,w.status FROM servers s JOIN workspaces w ON w.id=s.workspace_id
 WHERE s.workspace_id=? AND s.id=?`, p.WorkspaceID, p.ServerID).Scan(&gen, &status)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return gen, status, err
}

func recordHello(ctx context.Context, tx *db.Tx, p Peer, id, version, host, capabilities string) error {
	now := tx.Now().UnixMilli()
	return commandAffected(tx.ExecContext(ctx, `UPDATE servers SET connected=1,session_id=?,connected_ms=?,last_seen_ms=?,
 agent_version=?,host_info=?,capabilities=? WHERE workspace_id=? AND id=?`, id, now, now, version, host, capabilities, p.WorkspaceID, p.ServerID))
}

func clearSession(ctx context.Context, tx *db.Tx, p Peer, id string) error {
	_, err := tx.ExecContext(ctx, "UPDATE servers SET connected=0,session_id=NULL WHERE workspace_id=? AND id=? AND session_id=?", p.WorkspaceID, p.ServerID, id)
	return err
}

func touchSession(ctx context.Context, tx *db.Tx, p Peer, id string, stamp int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE servers SET last_seen_ms=? WHERE workspace_id=? AND id=? AND session_id=? AND last_seen_ms<?`,
		stamp, p.WorkspaceID, p.ServerID, id, stamp)
	return err
}

func resetSessions(ctx context.Context, tx *db.Tx) error {
	_, err := tx.ExecContext(ctx, "UPDATE servers SET connected=0,session_id=NULL WHERE connected<>0 OR session_id IS NOT NULL")
	return err
}

// UpdateFor returns the server's active agent.update command, whatever its version, or its completed one for
// version while the agent reports that version; "" when there is neither. An agent restored from an older snapshot
// reports another version and needs a new update. One update at a time keeps the agent from restarting twice in a row.
func UpdateFor(ctx context.Context, tx *db.Tx, serverID, version string) (string, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM agent_commands WHERE server_id=?1 AND name='agent.update'
 AND (state IN ('pending','sent','acked') OR state='done' AND json_extract(args,'$.version')=?2
  AND EXISTS(SELECT 1 FROM servers WHERE id=?1 AND agent_version=?2))
 ORDER BY created DESC LIMIT 1`,
		serverID, version).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func recordUpdatePhase(ctx context.Context, tx *db.Tx, id, phase string, atMS int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE agent_commands SET result=?,last_progress_ms=? WHERE id=?",
		`{"phase":"`+phase+`"}`, atMS, id)
	return err
}

func markSent(ctx context.Context, tx *db.Tx, p Peer, sessionID, id string, stamp int64, redelivery bool) (bool, error) {
	result, err := tx.ExecContext(ctx, `UPDATE agent_commands SET state='sent',sent_ms=? WHERE id=?
 AND (state='pending' OR ? AND state='sent' AND redeliver=1) AND (until_ms IS NULL OR until_ms>?)
 AND server_id IN(SELECT id FROM servers WHERE workspace_id=? AND id=? AND session_id=?)`,
		stamp, id, redelivery, stamp, p.WorkspaceID, p.ServerID, sessionID)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func replaceArgs(ctx context.Context, tx *db.Tx, p Peer, id string, args json.RawMessage) error {
	_, err := tx.ExecContext(ctx, `UPDATE agent_commands SET args=? WHERE id=? AND state='pending'`+owningServer,
		string(args), id, p.WorkspaceID, p.ServerID)
	return err
}

func failUnsent(ctx context.Context, tx *db.Tx, p Peer, id string) error {
	_, err := retryFinal(ctx, tx, commandFailure(p, commandRow{ID: id}, "agent offline"), "pending", 0)
	return err
}

func failDelivery(ctx context.Context, tx *db.Tx, p Peer, sessionID string, c commandRow, stamp int64) error {
	if c.Redeliver {
		_, err := tx.ExecContext(ctx, `UPDATE agent_commands SET state='pending',sent_ms=NULL WHERE id=? AND state='sent' AND sent_ms=?
   AND server_id IN(SELECT id FROM servers WHERE workspace_id=? AND id=? AND (session_id=? OR session_id IS NULL))`,
			c.ID, stamp, p.WorkspaceID, p.ServerID, sessionID)
		return err
	}
	_, err := retryFinal(ctx, tx, commandFailure(p, c, "agent offline"), "sent", stamp)
	return err
}

func recordProgress(ctx context.Context, tx *db.Tx, p Peer, id string, stamp int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE agent_commands SET last_progress_ms=? WHERE id=? AND state IN('pending','sent','acked')
 AND (last_progress_ms IS NULL OR last_progress_ms<=?)`+owningServer, stamp, id, stamp-(5*time.Second).Milliseconds(), p.WorkspaceID, p.ServerID)
	return err
}

func finishCommand(ctx context.Context, tx *db.Tx, p Peer, res CommandResult) error {
	var payload any
	if res.Result != nil {
		payload = string(res.Result)
	}
	return commandAffected(tx.ExecContext(ctx, "UPDATE agent_commands SET state=?,result=?,error=?,finished_ms=? WHERE id=?"+owningServer,
		res.State, payload, res.Error, tx.Now().UnixMilli(), res.ID, p.WorkspaceID, p.ServerID))
}

type hubResult struct {
	result CommandResult
	peer   Peer
}

const hubResultColumns = ` RETURNING id,name,state,error,server_id,
 (SELECT workspace_id FROM servers WHERE id=agent_commands.server_id)`

func sweepCommands(ctx context.Context, tx *db.Tx, retries string) ([]hubResult, error) {
	stamp := tx.Now().UnixMilli()
	return hubResults(tx.QueryContext(ctx, `UPDATE agent_commands SET
  state=CASE WHEN state='pending' THEN 'failed' ELSE 'outcome_unknown' END,
  error=CASE WHEN state<>'pending' THEN 'agent did not report'
             WHEN redeliver=0 THEN 'not delivered' ELSE 'agent offline' END, finished_ms=?
 WHERE finished_ms IS NULL AND id NOT IN (SELECT value FROM json_each(?)) AND (
 state='pending' AND (until_ms<=? OR redeliver=0 AND created<?)
 OR state IN('sent','acked') AND
  max(coalesce(sent_ms,0),coalesce(acked_ms,0),coalesce(last_progress_ms,0)) + (timeout_s+30)*1000 < ?)`+
		hubResultColumns, stamp, retries, stamp, stamp-(30*time.Second).Milliseconds(), stamp))
}

func hubResults(rows *sql.Rows, err error) ([]hubResult, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []hubResult
	for rows.Next() {
		var item hubResult
		if err := rows.Scan(&item.result.ID, &item.result.Name, &item.result.State, &item.result.Error,
			&item.peer.ServerID, &item.peer.WorkspaceID); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func failPendingOnStart(ctx context.Context, tx *db.Tx) ([]hubResult, error) {
	return hubResults(tx.QueryContext(ctx, `UPDATE agent_commands SET state='failed',error='hub restarted',finished_ms=?
 WHERE finished_ms IS NULL AND state='pending' AND redeliver=0`+hubResultColumns, tx.Now().UnixMilli()))
}

func retryFinal(ctx context.Context, tx *db.Tx, final hubResult, state string, sentMS int64) (bool, error) {
	out, err := tx.ExecContext(ctx, `UPDATE agent_commands SET state=?,error=?,finished_ms=?
 WHERE id=? AND state=? AND coalesce(sent_ms,0)=?`+owningServer,
		final.result.State, final.result.Error, tx.Now().UnixMilli(), final.result.ID, state, sentMS, final.peer.WorkspaceID, final.peer.ServerID)
	if err != nil {
		return false, err
	}
	count, err := out.RowsAffected()
	return count == 1, err
}

func pruneCommands(ctx context.Context, tx *db.Tx, cutoff int64, chunk int) (int64, error) {
	result, err := tx.ExecContext(ctx, `DELETE FROM agent_commands WHERE id IN(
 SELECT id FROM agent_commands WHERE finished_ms<? AND state IN('done','failed','outcome_unknown')
 ORDER BY finished_ms,id LIMIT ?)`, cutoff, chunk)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
