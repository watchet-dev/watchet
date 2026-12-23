package windows

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const (
	windowSelect = `SELECT w.id,w.workspace_id,w.name,w.repeat,w.start_local,w.time_zone,w.duration_min,w.weekdays,w.until_date,
 w.all_objects,w.next_start_ms,w.public_text,w.created,w.updated FROM maintenance_windows w WHERE `
	runSelect = `SELECT r.id,r.window_id,r.name,r.all_objects,r.start_ms,r.end_ms,r.public_text FROM maintenance_runs r WHERE `

	// unfinished keeps the windows with a run ahead or running (S20-WIN-4).
	unfinished = `(w.next_start_ms IS NOT NULL OR EXISTS(SELECT 1 FROM maintenance_runs r WHERE r.window_id=w.id AND r.end_ms>?))`
)

type scanner interface{ Scan(...any) error }

func collect[T any](rows *sql.Rows, err error, scan func(scanner) (T, error)) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func one[T any](item T, err error) (T, error) {
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return item, err
}

func scanWindow(row scanner) (Window, error) {
	var w Window
	var weekdays string
	err := row.Scan(&w.ID, &w.workspace, &w.Name, &w.Repeat, &w.Start, &w.TimeZone, &w.DurationMin, &weekdays, &w.Until,
		&w.All, &w.NextStartMS, &w.PublicText, &w.Created, &w.Updated)
	if err == nil {
		err = json.Unmarshal([]byte(weekdays), &w.Weekdays)
	}
	return w, err
}

func readWindow(ctx context.Context, q db.Querier, ws, id string) (Window, error) {
	return one(scanWindow(q.QueryRowContext(ctx, windowSelect+"w.workspace_id=? AND w.id=?", ws, id)))
}

func windowByRID(ctx context.Context, q db.Querier, ws, rid string) (Window, error) {
	return one(scanWindow(q.QueryRowContext(ctx, windowSelect+"w.workspace_id=? AND w.rid=?", ws, rid)))
}

func listWindows(ctx context.Context, q db.Querier, ws string, now int64) ([]Window, error) {
	rows, err := q.QueryContext(ctx, windowSelect+"w.workspace_id=? AND "+unfinished+
		" ORDER BY w.next_start_ms IS NULL,w.next_start_ms,w.id", ws, now)
	return collect(rows, err, scanWindow)
}

// countWindows counts the unfinished windows besides one, "" for all of them.
func countWindows(ctx context.Context, q db.Querier, ws, besides string, now int64) (n int, err error) {
	err = q.QueryRowContext(ctx, "SELECT count(*) FROM maintenance_windows w WHERE w.workspace_id=? AND w.id<>? AND "+unfinished,
		ws, besides, now).Scan(&n)
	return n, err
}

func dueWindows(ctx context.Context, q db.Querier, before int64) ([]Window, error) {
	rows, err := q.QueryContext(ctx, windowSelect+"w.next_start_ms<=? ORDER BY w.next_start_ms,w.id", before)
	return collect(rows, err, scanWindow)
}

func encodeDays(days []int) (string, error) {
	encoded, err := json.Marshal(slices.Sorted(slices.Values(append([]int{}, days...))))
	if err != nil || len(days) == 0 {
		return "[]", err
	}
	return string(encoded), nil
}

func insertWindow(ctx context.Context, tx *db.Tx, w Window, rid *string) error {
	weekdays, err := encodeDays(w.Weekdays)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO maintenance_windows (id,workspace_id,name,repeat,start_local,time_zone,duration_min,
 weekdays,until_date,all_objects,next_start_ms,public_text,rid,created,updated) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		w.ID, w.workspace, w.Name, w.Repeat, w.Start, w.TimeZone, w.DurationMin, weekdays, w.Until, w.All,
		w.NextStartMS, w.PublicText, rid, w.Created, w.Updated)
	return err
}

func updateWindow(ctx context.Context, tx *db.Tx, w Window) error {
	weekdays, err := encodeDays(w.Weekdays)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE maintenance_windows SET name=?,repeat=?,start_local=?,time_zone=?,duration_min=?,weekdays=?,
 until_date=?,all_objects=?,next_start_ms=?,public_text=?,updated=? WHERE workspace_id=? AND id=?`,
		w.Name, w.Repeat, w.Start, w.TimeZone, w.DurationMin, weekdays, w.Until, w.All, w.NextStartMS, w.PublicText, w.Updated,
		w.workspace, w.ID)
	return err
}

func setNext(ctx context.Context, tx *db.Tx, id string, next *int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE maintenance_windows SET next_start_ms=? WHERE id=?", next, id)
	return err
}

func deleteWindow(ctx context.Context, tx *db.Tx, ws, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM maintenance_windows WHERE workspace_id=? AND id=?", ws, id)
	return err
}

func setObjects(ctx context.Context, tx *db.Tx, id string, objects []Object) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM maintenance_window_items WHERE window_id=?", id); err != nil {
		return err
	}
	for _, o := range objects {
		if _, err := tx.ExecContext(ctx, "INSERT INTO maintenance_window_items (window_id,object_type,object_id) VALUES (?,?,?)",
			id, o.Type, o.ID); err != nil {
			return err
		}
	}
	return nil
}

func scanObject(row scanner) (Object, error) {
	var o Object
	err := row.Scan(&o.Type, &o.ID)
	return o, err
}

func windowObjects(ctx context.Context, q db.Querier, id string) ([]Object, error) {
	rows, err := q.QueryContext(ctx, "SELECT object_type,object_id FROM maintenance_window_items WHERE window_id=? ORDER BY object_type,object_id", id)
	return collect(rows, err, scanObject)
}

func runObjects(ctx context.Context, q db.Querier, id string) ([]Object, error) {
	rows, err := q.QueryContext(ctx, "SELECT object_type,object_id FROM maintenance_run_items WHERE run_id=? ORDER BY object_type,object_id", id)
	return collect(rows, err, scanObject)
}

func scanRun(row scanner) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.WindowID, &r.Name, &r.All, &r.StartMS, &r.EndMS, &r.PublicText)
	return r, err
}

// insertRun stores a run with its objects; a run of the same window and start is already there after a repeat.
func insertRun(ctx context.Context, tx *db.Tx, ws string, r Run, objects []Object) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO maintenance_runs (id,workspace_id,window_id,name,all_objects,start_ms,end_ms,public_text)
 VALUES (?,?,?,?,?,?,?,?) ON CONFLICT (window_id,start_ms) DO NOTHING`, r.ID, ws, r.WindowID, r.Name, r.All, r.StartMS, r.EndMS, r.PublicText)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	for _, o := range objects {
		if _, err := tx.ExecContext(ctx, "INSERT INTO maintenance_run_items (run_id,object_type,object_id) VALUES (?,?,?)",
			r.ID, o.Type, o.ID); err != nil {
			return err
		}
	}
	return nil
}

func readRun(ctx context.Context, q db.Querier, ws, id string) (Run, error) {
	return one(scanRun(q.QueryRowContext(ctx, runSelect+"r.workspace_id=? AND r.id=?", ws, id)))
}

func runningRuns(ctx context.Context, q db.Querier, ws string, now int64) ([]Run, error) {
	rows, err := q.QueryContext(ctx, runSelect+"r.workspace_id=? AND r.start_ms<=? AND r.end_ms>? ORDER BY r.end_ms,r.id", ws, now, now)
	return collect(rows, err, scanRun)
}

func pastRuns(ctx context.Context, q db.Querier, ws string, now, beforeMS int64, beforeID string, limit int) ([]Run, error) {
	rows, err := q.QueryContext(ctx, runSelect+`r.workspace_id=? AND r.end_ms<=? AND (r.end_ms<? OR r.end_ms=? AND r.id<?)
 ORDER BY r.end_ms DESC,r.id DESC LIMIT ?`, ws, now, beforeMS, beforeMS, beforeID, limit)
	return collect(rows, err, scanRun)
}

// nextRun returns the start of the window's run that is created but has not begun, nil for none.
func nextRun(ctx context.Context, q db.Querier, window string, now int64) (next *int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT min(start_ms) FROM maintenance_runs WHERE window_id=? AND start_ms>?", window, now).Scan(&next)
	return next, err
}

func started(ctx context.Context, q db.Querier, window string, now int64) (found bool, err error) {
	err = q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM maintenance_runs WHERE window_id=? AND start_ms<=?)", window, now).Scan(&found)
	return found, err
}

func dropUnstarted(ctx context.Context, tx *db.Tx, window string, now int64) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM maintenance_runs WHERE window_id=? AND start_ms>?", window, now)
	return err
}

func endRuns(ctx context.Context, tx *db.Tx, window string, now int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE maintenance_runs SET end_ms=? WHERE window_id=? AND start_ms<=? AND end_ms>?", now, window, now, now)
	return err
}

func endRun(ctx context.Context, tx *db.Tx, ws, id string, now int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE maintenance_runs SET end_ms=? WHERE workspace_id=? AND id=? AND start_ms<=? AND end_ms>?",
		now, ws, id, now, now)
	return err
}

// Covers reports whether runs of the workspace cover every one of the objects at a time; without objects only a run
// of the whole workspace does (S20-ALR-2).
func Covers(ctx context.Context, q db.Querier, ws string, objects []Object, at time.Time) (bool, error) {
	now := at.UnixMilli()
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM maintenance_runs
 WHERE workspace_id=? AND all_objects=1 AND start_ms<=? AND end_ms>?)`, ws, now, now).Scan(&found)
	if err != nil || found {
		return found, err
	}
	for _, o := range objects {
		err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM maintenance_runs r JOIN maintenance_run_items i ON i.run_id=r.id
 WHERE r.workspace_id=? AND r.start_ms<=? AND r.end_ms>? AND i.object_type=? AND i.object_id=?)`, ws, now, now, o.Type, o.ID).Scan(&found)
		if err != nil || !found {
			return false, err
		}
	}
	return len(objects) > 0, nil
}

// LastEnd returns the latest end, after since and up to now, of a run that covered one of the objects; zero for none.
func LastEnd(ctx context.Context, q db.Querier, ws string, objects []Object, since, now time.Time) (time.Time, error) {
	encoded, err := json.Marshal(objects)
	if err != nil {
		return time.Time{}, err
	}
	var end sql.NullInt64
	err = q.QueryRowContext(ctx, `SELECT max(r.end_ms) FROM maintenance_runs r
 WHERE r.workspace_id=? AND r.end_ms>? AND r.end_ms<=? AND (r.all_objects=1 OR EXISTS(SELECT 1 FROM maintenance_run_items i
 JOIN json_each(?) o ON i.object_type=o.value->>'type' AND i.object_id=o.value->>'id' WHERE i.run_id=r.id))`,
		ws, since.UnixMilli(), now.UnixMilli(), string(encoded)).Scan(&end)
	if err != nil || !end.Valid {
		return time.Time{}, err
	}
	return time.UnixMilli(end.Int64), nil
}

type coverRow struct {
	object string
	span   Span
}

// CoverOf reads when runs covered the workspace's objects of one type between two times in milliseconds.
func CoverOf(ctx context.Context, q db.Querier, ws, typ string, from, to int64) (Cover, error) {
	rows, err := q.QueryContext(ctx, `SELECT '',start_ms,end_ms FROM maintenance_runs
 WHERE workspace_id=? AND all_objects=1 AND start_ms<? AND end_ms>?
 UNION ALL SELECT i.object_id,r.start_ms,r.end_ms FROM maintenance_runs r JOIN maintenance_run_items i ON i.run_id=r.id
 WHERE r.workspace_id=? AND r.all_objects=0 AND r.start_ms<? AND r.end_ms>? AND i.object_type=?`, ws, to, from, ws, to, from, typ)
	found, err := collect(rows, err, func(row scanner) (c coverRow, err error) {
		err = row.Scan(&c.object, &c.span.From, &c.span.To)
		return c, err
	})
	if err != nil {
		return Cover{}, err
	}
	cover := Cover{objects: make(map[string][]Span)}
	for _, row := range found {
		if row.object == "" {
			cover.all = append(cover.all, row.span)
		} else {
			cover.objects[row.object] = append(cover.objects[row.object], row.span)
		}
	}
	return cover, nil
}

// ScanItems reads the (id, name, group_id) rows of a Lister's query.
func ScanItems(rows *sql.Rows, err error) ([]Item, error) {
	return collect(rows, err, func(row scanner) (item Item, err error) {
		err = row.Scan(&item.ID, &item.Name, &item.GroupID)
		return item, err
	})
}

const (
	pruneRuns = `DELETE FROM maintenance_runs WHERE id IN (SELECT id FROM maintenance_runs WHERE end_ms<? LIMIT ?)`
	// Finished windows go once no run of theirs is ahead or running; their past runs keep the name.
	pruneWindows = `DELETE FROM maintenance_windows WHERE id IN (SELECT w.id FROM maintenance_windows w
 WHERE w.next_start_ms IS NULL AND w.updated<? AND NOT EXISTS(SELECT 1 FROM maintenance_runs r WHERE r.window_id=w.id AND r.end_ms>?) LIMIT ?)`
	purgeRuns    = `DELETE FROM maintenance_runs WHERE id IN (SELECT id FROM maintenance_runs WHERE workspace_id=? LIMIT ?)`
	purgeWindows = `DELETE FROM maintenance_windows WHERE id IN (SELECT id FROM maintenance_windows WHERE workspace_id=? LIMIT ?)`
)

func purgeDue(ctx context.Context, q db.Querier, ws string, now int64) (due bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces
 WHERE id=? AND status='deleted' AND purged_ms IS NULL AND purge_at<=?)`, ws, now).Scan(&due)
	return due, err
}

func deleteChunk(ctx context.Context, tx *db.Tx, query string, args ...any) (int64, error) {
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
