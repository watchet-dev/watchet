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

// AuditView is the public representation of an audit entry.
type AuditView struct {
	ID          int64           `json:"id"`
	TimestampMS int64           `json:"ts_ms"`
	Actor       AuditActor      `json:"actor"`
	IP          string          `json:"ip"`
	Workspace   *AuditWorkspace `json:"workspace"`
	Action      string          `json:"action"`
	Target      AuditTarget     `json:"target"`
	Meta        json.RawMessage `json:"meta"`
}

type AuditActor struct {
	Kind  string  `json:"kind"`
	ID    *string `json:"id"`
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

type AuditWorkspace struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
}

type AuditTarget struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// AuditFilter describes a page of newest-first audit entries.
type AuditFilter struct {
	WorkspaceID   *string
	WorkspaceSlug string
	Action        string
	TargetID      string
	Before        *int64
	Limit         int
	MetadataOnly  bool
	HideIP        bool
}

// ListAudit reads entries visible in the requested scope.
func ListAudit(ctx context.Context, q db.Querier, f AuditFilter) (items []AuditView, err error) {
	rows, err := q.QueryContext(ctx, `
		SELECT a.id, a.ts_ms,
		       CASE WHEN a.actor IN ('cli', 'system', 'telegram') THEN a.actor ELSE 'user' END,
		       CASE WHEN a.actor NOT IN ('cli', 'system', 'telegram') THEN a.actor END, u.name, u.email,
		       CASE WHEN ? THEN '' ELSE a.ip END,
		       a.workspace_id, w.slug, a.action, a.target_type, a.target_id, a.meta
		FROM audit_log a
		LEFT JOIN users u ON u.id = a.actor
		LEFT JOIN workspaces w ON w.id = a.workspace_id
		WHERE (? IS NULL OR a.workspace_id = ?)
		  AND (? = '' OR w.slug = ?)
		  AND (? IS NULL OR a.id < ?)
		  AND (? = '' OR a.action = ? OR (? AND substr(a.action, 1, length(?)) = ?))
		  AND (? = '' OR a.target_id = ?)
		  AND (NOT ? OR a.workspace_id IS NULL OR substr(a.action, 1, 7) IN ('member.', 'invite.')
		       OR substr(a.action, 1, 10) = 'workspace.')
		ORDER BY a.id DESC LIMIT ?`, f.HideIP, f.WorkspaceID, f.WorkspaceID, f.WorkspaceSlug, f.WorkspaceSlug,
		f.Before, f.Before, f.Action, f.Action, strings.HasSuffix(f.Action, "."), f.Action, f.Action, f.TargetID, f.TargetID, f.MetadataOnly, f.Limit)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var row AuditView
		var workspaceID, slug *string
		var meta string
		if err := rows.Scan(&row.ID, &row.TimestampMS, &row.Actor.Kind, &row.Actor.ID, &row.Actor.Name, &row.Actor.Email,
			&row.IP, &workspaceID, &slug, &row.Action, &row.Target.Type, &row.Target.ID, &meta); err != nil {
			return nil, err
		}
		if workspaceID != nil && slug != nil {
			row.Workspace = &AuditWorkspace{ID: *workspaceID, Slug: *slug}
		}
		row.Meta = json.RawMessage(meta)
		items = append(items, row)
	}
	return items, rows.Err()
}
