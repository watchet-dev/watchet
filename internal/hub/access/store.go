// Package access owns the Stage 0 audit store.
package access

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/redact"
)

// NewAuditEntry contains the fields provided by the audit writer.
type NewAuditEntry struct {
	Actor, IP, Action, TargetType, TargetID string
	WorkspaceID                             *string
	Meta                                    string
}

// AuditEntry is a stored audit record.
type AuditEntry struct {
	NewAuditEntry
	ID, TimestampMS int64
}

// InsertAudit adds a row to the append-only audit log.
func InsertAudit(ctx context.Context, tx *db.Tx, entry NewAuditEntry) (int64, error) {
	meta := redact.String(strings.TrimSpace(entry.Meta))
	if meta == "" {
		meta = "{}"
	}
	if len(meta) > 4096 || meta[0] != '{' || !json.Valid([]byte(meta)) {
		return 0, errors.New("audit meta must be a JSON object of at most 4096 bytes")
	}
	var id int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO audit_log (ts_ms, actor, ip, workspace_id, action, target_type, target_id, meta)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		tx.Now().UnixMilli(), entry.Actor, entry.IP, entry.WorkspaceID, entry.Action, entry.TargetType, entry.TargetID, meta).Scan(&id)
	return id, err
}

// WorkspaceAuditByID finds an audit row in the requested workspace.
func WorkspaceAuditByID(ctx context.Context, q db.Querier, workspaceID string, id int64) (AuditEntry, error) {
	var entry AuditEntry
	err := q.QueryRowContext(ctx, `
		SELECT id, ts_ms, actor, ip, workspace_id, action, target_type, target_id, meta FROM audit_log
		WHERE workspace_id = ? AND id = ?`, workspaceID, id).
		Scan(&entry.ID, &entry.TimestampMS, &entry.Actor, &entry.IP, &entry.WorkspaceID, &entry.Action, &entry.TargetType, &entry.TargetID, &entry.Meta)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return entry, err
}
