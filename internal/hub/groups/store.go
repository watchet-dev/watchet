package groups

import (
	"context"
	"database/sql"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

const groupSelect = `SELECT id,name,created,updated FROM item_groups WHERE workspace_id=?`

type scanner interface{ Scan(...any) error }

func scanGroup(row scanner) (Group, error) {
	var g Group
	err := row.Scan(&g.ID, &g.Name, &g.Created, &g.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Group{}, db.ErrNotFound
	}
	return g, err
}

func readGroup(ctx context.Context, q db.Querier, ws, id string) (Group, error) {
	return scanGroup(q.QueryRowContext(ctx, groupSelect+" AND id=?", ws, id))
}

// Purge deletes every group of a deleted workspace.
func Purge(ctx context.Context, tx *db.Tx, ws string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM item_groups WHERE workspace_id=?", ws)
	return err
}

func listGroups(ctx context.Context, q db.Querier, ws string) ([]Group, error) {
	rows, err := q.QueryContext(ctx, groupSelect, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Group{}
	for rows.Next() {
		g, err := scanGroup(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, g)
	}
	return items, rows.Err()
}

func insertGroup(ctx context.Context, tx *db.Tx, ws string, g Group) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO item_groups (id,workspace_id,name,created,updated) VALUES (?,?,?,?,?)`,
		g.ID, ws, g.Name, g.Created, g.Updated)
	return err
}

func renameGroup(ctx context.Context, tx *db.Tx, ws, id, name string, now int64) error {
	return affected(tx.ExecContext(ctx, `UPDATE item_groups SET name=?,updated=? WHERE workspace_id=? AND id=?`,
		name, now, ws, id))
}

func deleteGroup(ctx context.Context, tx *db.Tx, ws, id string) error {
	return affected(tx.ExecContext(ctx, `DELETE FROM item_groups WHERE workspace_id=? AND id=?`, ws, id))
}

// Exists reports whether the group is in the workspace.
func Exists(ctx context.Context, q db.Querier, ws, id string) (bool, error) {
	var found bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM item_groups WHERE workspace_id=? AND id=?)`, ws, id).
		Scan(&found)
	return found, err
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

// Rows is the part of *sql.Rows that ScanCounts reads.
type Rows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close() error
}

// ScanCounts reads the (group_id, count) rows of a Counter's query.
func ScanCounts(rows Rows, err error) (map[string]int, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int)
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// WindowObjects lists a workspace's groups for maintenance windows (a windows.Lister).
func WindowObjects(ctx context.Context, q db.Querier, ws string) ([]windows.Item, error) {
	return windows.ScanItems(q.QueryContext(ctx, "SELECT id,name,NULL FROM item_groups WHERE workspace_id=?", ws))
}
