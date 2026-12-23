package reports

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

const scheduleSelect = `SELECT r.id,r.workspace_id,r.name,r.scope,r.group_id,r.period,r.hour,r.time_zone,r.lang,r.form,r.next_ms,r.created,r.updated,
 (SELECT coalesce(json_group_array(site_id),'[]') FROM report_schedule_sites WHERE schedule_id=r.id),
 (SELECT coalesce(json_group_array(channel_id),'[]') FROM report_schedule_channels WHERE schedule_id=r.id)
 FROM report_schedules r WHERE `

func scanSchedule(row interface{ Scan(...any) error }) (Schedule, error) {
	var s Schedule
	var siteIDs, channelIDs string
	err := row.Scan(&s.ID, &s.workspace, &s.Name, &s.Scope.Scope, &s.GroupID, &s.Period, &s.Hour, &s.TimeZone, &s.Lang, &s.Form,
		&s.NextMS, &s.Created, &s.Updated, &siteIDs, &channelIDs)
	if err != nil {
		return s, err
	}
	return s, errors.Join(json.Unmarshal([]byte(siteIDs), &s.SiteIDs), json.Unmarshal([]byte(channelIDs), &s.ChannelIDs))
}

func querySchedules(ctx context.Context, q db.Querier, where string, args ...any) ([]Schedule, error) {
	rows, err := q.QueryContext(ctx, scheduleSelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Schedule
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func listSchedules(ctx context.Context, q db.Querier, ws string) ([]Schedule, error) {
	return querySchedules(ctx, q, "r.workspace_id=? ORDER BY r.created,r.id", ws)
}

// dueSchedules is a platform-only traversal: the schedules of active workspaces whose time has come.
func dueSchedules(ctx context.Context, q db.Querier, now int64) ([]Schedule, error) {
	return querySchedules(ctx, q, `r.next_ms<=? AND EXISTS(SELECT 1 FROM workspaces w WHERE w.id=r.workspace_id AND w.status='active')
 ORDER BY r.next_ms,r.id`, now)
}

func readSchedule(ctx context.Context, q db.Querier, ws, id string) (Schedule, error) {
	s, err := scanSchedule(q.QueryRowContext(ctx, scheduleSelect+"r.workspace_id=? AND r.id=?", ws, id))
	return s, missing(err)
}

func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}

func scheduleByRID(ctx context.Context, q db.Querier, ws string, rid *string) (id string, err error) {
	err = q.QueryRowContext(ctx, "SELECT id FROM report_schedules WHERE workspace_id=? AND rid=?", ws, rid).Scan(&id)
	return id, missing(err)
}

// allKnown reports whether every id a field names is of the workspace.
func allKnown(ctx context.Context, q db.Querier, ws, field string, ids []string) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	tables := map[string]string{"group_id": "item_groups", "site_ids": "sites", "channel_ids": "notification_channels"}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return false, err
	}
	var n int
	err = q.QueryRowContext(ctx, "SELECT count(*) FROM "+tables[field]+" WHERE workspace_id=? AND id IN (SELECT value FROM json_each(?))",
		ws, string(encoded)).Scan(&n)
	return n == len(ids), err
}

func putSchedule(ctx context.Context, tx *db.Tx, s Schedule) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO report_schedules (id,workspace_id,name,scope,group_id,period,hour,time_zone,lang,form,next_ms,rid,created,updated)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET name=excluded.name,scope=excluded.scope,group_id=excluded.group_id,
 period=excluded.period,hour=excluded.hour,time_zone=excluded.time_zone,lang=excluded.lang,form=excluded.form,next_ms=excluded.next_ms,
 updated=excluded.updated WHERE workspace_id=excluded.workspace_id`, s.ID, s.workspace, s.Name, s.Scope.Scope, s.GroupID, s.Period, s.Hour,
		s.TimeZone, s.Lang, s.Form, s.NextMS, s.RID, s.Created, s.Updated); err != nil {
		return err
	}
	for table, ids := range map[string][]string{"report_schedule_sites (schedule_id,site_id)": s.SiteIDs, "report_schedule_channels (schedule_id,channel_id)": s.ChannelIDs} {
		name, _, _ := strings.Cut(table, " ")
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+name+" WHERE schedule_id=?", s.ID); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, "INSERT INTO "+table+" VALUES (?,?)", s.ID, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func setNext(ctx context.Context, tx *db.Tx, id string, next int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE report_schedules SET next_ms=? WHERE id=?", next, id)
	return err
}

func deleteSchedule(ctx context.Context, tx *db.Tx, ws, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM report_schedules WHERE workspace_id=? AND id=?", ws, id)
	return err
}

// insertSending claims a period; false when it was sent before, or the same request already sent it (S21-SCH-2).
func insertSending(ctx context.Context, tx *db.Tx, s Schedule, id string, r Report, manual bool, stored alerting.Attachment, rid *string) (bool, error) {
	encoded, err := json.Marshal(stored)
	if err != nil {
		return false, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO report_sendings (id,workspace_id,schedule_id,first_day,last_day,manual,report,rid,created)
 VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, id, s.workspace, s.ID, r.From, r.To, manual, string(encoded), rid, tx.Now().UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func workspaceNames(ctx context.Context, q db.Querier, ws string) (slug, name string, err error) {
	err = q.QueryRowContext(ctx, "SELECT slug,name FROM workspaces WHERE id=?", ws).Scan(&slug, &name)
	return slug, name, err
}

const (
	pruneSendings = "DELETE FROM report_sendings WHERE id IN (SELECT id FROM report_sendings WHERE created<? LIMIT ?)"

	purgedWorkspace = ` WHERE t.workspace_id=? AND EXISTS(SELECT 1 FROM workspaces w WHERE w.id=t.workspace_id AND w.status='deleted'
 AND w.purged_ms IS NULL AND w.purge_at<=?) LIMIT ?)`
	purgeSendings  = "DELETE FROM report_sendings WHERE id IN (SELECT t.id FROM report_sendings t" + purgedWorkspace
	purgeSchedules = "DELETE FROM report_schedules WHERE id IN (SELECT t.id FROM report_schedules t" + purgedWorkspace
)

func deleteChunk(ctx context.Context, tx *db.Tx, query string, args ...any) (int64, error) {
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
