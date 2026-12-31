package errtrack

import (
	"context"
	"encoding/json"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// spikeCandidates returns the hourly counts of the project's open issues with enough recent events for a spike. The
// fallback issue holds many kinds of errors and has a notice of its own (S4-ALR-8).
func spikeCandidates(ctx context.Context, q db.Querier, scope projectScope, now time.Time) ([]issueHours, error) {
	hour := now.Truncate(time.Hour).Unix()
	previous, dayStart, oldest := hour-3600, hour-24*3600, hour-25*3600
	rows, err := q.QueryContext(ctx, `SELECT i.id, i.title, i.culprit, i.level, i.environments, i.last_spike_alert_ms,
			COALESCE(sum(c.n) FILTER (WHERE c.ts=?),0) AS current_n, COALESCE(sum(c.n) FILTER (WHERE c.ts=?),0) AS previous_n,
			COALESCE(sum(c.n) FILTER (WHERE c.ts>=? AND c.ts<?),0), COALESCE(sum(c.n) FILTER (WHERE c.ts=?),0)
		FROM error_projects p JOIN error_issues i ON i.project_id=p.id
		JOIN error_counts_1h c ON c.issue_id=i.id AND c.ts BETWEEN ? AND ?
		WHERE p.workspace_id=? AND p.id=? AND p.deleted_ms IS NULL AND i.last_received_ms>=? AND i.status='unresolved'
			AND i.fingerprint<>?
		GROUP BY i.id HAVING current_n+previous_n>=? ORDER BY i.id`,
		hour, previous, dayStart, hour, oldest, oldest, hour,
		scope.workspace, scope.project, previous*1000, fallbackFingerprint, spikeFloor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []issueHours
	for rows.Next() {
		var h issueHours
		var names []byte
		if err := rows.Scan(&h.id, &h.title, &h.culprit, &h.level, &names, &h.lastAlert,
			&h.current, &h.previous, &h.day, &h.oldest); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(names, &h.environments); err != nil {
			return nil, err
		}
		list = append(list, h)
	}
	return list, rows.Err()
}

func issueUnresolved(ctx context.Context, q db.Querier, scope projectScope, id string) (bool, error) {
	var is bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+scopedIssue+` AND i.status='unresolved')`,
		scope.workspace, scope.project, id).Scan(&is)
	return is, err
}

func setSpikeAlert(ctx context.Context, tx *db.Tx, scope projectScope, id string, at int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE error_issues SET last_spike_alert_ms=? WHERE id=(SELECT i.id`+scopedIssue+`)`,
		at, scope.workspace, scope.project, id)
	return requireChange(res, err)
}
