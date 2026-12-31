package alerting

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Thresholds returns the thresholds that overrides of a kind's rule set for single sources of a workspace, by source.
func Thresholds(ctx context.Context, q db.Querier, workspaceID, kind string) (map[string]float64, error) {
	rows, err := q.QueryContext(ctx, `SELECT target_id,threshold FROM alert_rules
 WHERE ifnull(workspace_id,'')=? AND kind=? AND target_id<>'' AND threshold>0`, workspaceID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]float64)
	for rows.Next() {
		var source string
		var threshold float64
		if err := rows.Scan(&source, &threshold); err != nil {
			return nil, err
		}
		result[source] = threshold
	}
	return result, rows.Err()
}

// SetThreshold gives one source its own threshold in an override of the kind's rule; a new override repeats the
// workspace rule otherwise. A threshold of 0 takes it back, and an override that then repeats the workspace rule goes,
// so that the source follows the rule again. The caller writes the audit row.
func (e *Engine) SetThreshold(ctx context.Context, tx *db.Tx, workspaceID, kind, sourceID string, threshold float64) error {
	spec, ok := e.Kind(kind)
	if !ok || spec.HubLevel {
		return fmt.Errorf("no workspace rule of kind %q", kind)
	}
	now := tx.Now().UnixMilli()
	result, err := tx.ExecContext(ctx, `UPDATE alert_rules SET threshold=?,updated=?
 WHERE workspace_id=? AND kind=? AND target_type=? AND target_id=?`, threshold, now, workspaceID, kind, spec.SourceType, sourceID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	switch {
	case err != nil:
		return err
	case threshold == 0:
		return dropRepeating(ctx, tx, workspaceID, spec, sourceID)
	case changed > 0:
		return nil
	}
	if err := seedRule(ctx, tx, &workspaceID, db.NewID(e.clock), spec); err != nil {
		return err
	}
	id := db.NewID(e.clock)
	if _, err := tx.ExecContext(ctx, `INSERT INTO alert_rules
 (id,workspace_id,name,kind,target_type,target_id,threshold,duration_s,repeat_s,enabled,created,updated)
 SELECT ?,workspace_id,name,kind,target_type,?,?,duration_s,repeat_s,enabled,?,? FROM alert_rules
 WHERE workspace_id=? AND kind=? AND target_type=? AND target_id=''`,
		id, sourceID, threshold, now, now, workspaceID, kind, spec.SourceType); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO alert_rule_channels (rule_id,channel_id)
 SELECT ?,c.channel_id FROM alert_rule_channels c JOIN alert_rules r ON r.id=c.rule_id
 WHERE r.workspace_id=? AND r.kind=? AND r.target_type=? AND r.target_id=''`, id, workspaceID, kind, spec.SourceType)
	return err
}

// dropRepeating removes an override that says nothing its workspace rule does not. Its open incident moves to that
// rule, whose reminders it goes on with.
func dropRepeating(ctx context.Context, tx *db.Tx, workspaceID string, spec KindSpec, sourceID string) error {
	const channels = "SELECT channel_id FROM alert_rule_channels WHERE rule_id="
	var override, global string
	err := tx.QueryRowContext(ctx, `SELECT o.id,g.id FROM alert_rules o JOIN alert_rules g ON g.workspace_id=o.workspace_id
 AND g.kind=o.kind AND g.target_type=o.target_type AND g.target_id='' AND g.duration_s=o.duration_s
 AND g.repeat_s=o.repeat_s AND g.enabled=o.enabled
 WHERE o.workspace_id=? AND o.kind=? AND o.target_type=? AND o.target_id=? AND o.target_id<>''
 AND NOT EXISTS (`+channels+`o.id EXCEPT `+channels+`g.id) AND NOT EXISTS (`+channels+`g.id EXCEPT `+channels+`o.id)`,
		workspaceID, spec.Name, spec.SourceType, sourceID).Scan(&override, &global)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE incidents SET rule_id=? WHERE workspace_id=? AND rule_id=? AND state='open'",
		global, workspaceID, override); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM alert_rules WHERE workspace_id=? AND id=?", workspaceID, override)
	return err
}

// DropOverride removes the override of a kind for a source that is being deleted.
func DropOverride(ctx context.Context, tx *db.Tx, workspaceID, kind, sourceID string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM alert_rules WHERE workspace_id=? AND kind=? AND target_id=? AND target_id<>''",
		workspaceID, kind, sourceID)
	return err
}
