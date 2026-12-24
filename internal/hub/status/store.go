package status

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

const pageSelect = `SELECT p.id,p.workspace_id,p.code,p.slug,p.title,p.intro,p.lang,p.time_zone,p.enabled,p.indexed,p.hide_incidents,
 p.created,p.updated
 FROM status_pages p WHERE `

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

func scanPage(row scanner) (Page, error) {
	var p Page
	err := row.Scan(&p.ID, &p.workspace, &p.Code, &p.Slug, &p.Title, &p.Intro, &p.Lang, &p.TimeZone, &p.Enabled, &p.Indexed,
		&p.HideIncidents, &p.Created, &p.Updated)
	return p, err
}

func readPage(ctx context.Context, q db.Querier, ws, id string) (Page, error) {
	p, err := scanPage(q.QueryRowContext(ctx, pageSelect+"p.workspace_id=? AND p.id=?", ws, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return p, err
}

func listPages(ctx context.Context, q db.Querier, ws string) ([]Page, error) {
	rows, err := q.QueryContext(ctx, pageSelect+"p.workspace_id=? ORDER BY p.created,p.id", ws)
	return collect(rows, err, scanPage)
}

// publicPages returns the pages of a workspace visitors may open, none when it is not active (S21-PUB-1).
func publicPages(ctx context.Context, q db.Querier, ws string) ([]Page, error) {
	rows, err := q.QueryContext(ctx, pageSelect+`p.workspace_id=? AND p.enabled=1 AND EXISTS(SELECT 1 FROM workspaces w
 WHERE w.id=p.workspace_id AND w.status='active') ORDER BY p.id`, ws)
	return collect(rows, err, scanPage)
}

// publicWorkspaces is a platform-only traversal: the workspaces with a page that is on.
func publicWorkspaces(ctx context.Context, q db.Querier) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT DISTINCT workspace_id FROM status_pages WHERE enabled=1")
	return collect(rows, err, func(row scanner) (ws string, err error) {
		err = row.Scan(&ws)
		return ws, err
	})
}

func countPages(ctx context.Context, q db.Querier, ws string) (n int64, err error) {
	err = q.QueryRowContext(ctx, "SELECT count(*) FROM status_pages WHERE workspace_id=?", ws).Scan(&n)
	return n, err
}

func codeTaken(ctx context.Context, q db.Querier, code string) (taken bool, err error) {
	err = q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM status_pages WHERE code=?)", code).Scan(&taken)
	return taken, err
}

// pageByRID returns the page an earlier run of the same request made.
func pageByRID(ctx context.Context, q db.Querier, ws string, rid *string) (id string, err error) {
	err = q.QueryRowContext(ctx, "SELECT id FROM status_pages WHERE workspace_id=? AND rid=?", ws, rid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		err = db.ErrNotFound
	}
	return id, err
}

func putPage(ctx context.Context, tx *db.Tx, p Page) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO status_pages (id,workspace_id,code,slug,title,intro,lang,time_zone,enabled,indexed,
 hide_incidents,rid,created,updated)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET code=excluded.code,slug=excluded.slug,title=excluded.title,intro=excluded.intro,
 lang=excluded.lang,time_zone=excluded.time_zone,enabled=excluded.enabled,indexed=excluded.indexed,
 hide_incidents=excluded.hide_incidents,updated=excluded.updated
 WHERE workspace_id=excluded.workspace_id`,
		p.ID, p.workspace, p.Code, p.Slug, p.Title, p.Intro, p.Lang, p.TimeZone, p.Enabled, p.Indexed, p.HideIncidents, p.rid, p.Created, p.Updated)
	return err
}

func deletePage(ctx context.Context, tx *db.Tx, ws, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM status_pages WHERE workspace_id=? AND id=?", ws, id)
	return err
}

func setItems(ctx context.Context, tx *db.Tx, page string, items []Item) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM status_page_items WHERE page_id=?", page); err != nil {
		return err
	}
	for n, item := range items {
		metrics, err := json.Marshal(append([]string{}, item.Metrics...))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO status_page_items (page_id,kind,object_id,position,public_name,metrics)
 VALUES (?,?,?,?,?,?)`, page, item.Kind, item.ID, n, item.PublicName, string(metrics)); err != nil {
			return err
		}
	}
	return nil
}

func pageItems(ctx context.Context, q db.Querier, page string) ([]Item, error) {
	rows, err := q.QueryContext(ctx, `SELECT kind,object_id,public_name,metrics FROM status_page_items
 WHERE page_id=? ORDER BY position,kind,object_id`, page)
	return collect(rows, err, func(row scanner) (Item, error) {
		var item Item
		var metrics string
		err := row.Scan(&item.Kind, &item.ID, &item.PublicName, &metrics)
		if err == nil {
			err = json.Unmarshal([]byte(metrics), &item.Metrics)
		}
		return item, err
	})
}

// Message is what the team tells visitors about an incident (S21-INC-2).
type Message struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Created  int64  `json:"created"`
	incident string
}

func scanMessage(row scanner) (m Message, err error) {
	err = row.Scan(&m.ID, &m.incident, &m.Text, &m.Created)
	return m, err
}

const messageSelect = "SELECT m.id,m.incident_id,m.text,m.created FROM incident_messages m WHERE m.workspace_id=? AND "

func messagesOf(ctx context.Context, q db.Querier, ws string, incidents []string) ([]Message, error) {
	encoded, err := json.Marshal(incidents)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, messageSelect+"m.incident_id IN (SELECT value FROM json_each(?)) ORDER BY m.created,m.id",
		ws, string(encoded))
	return collect(rows, err, scanMessage)
}

// insertMessage reports false for a request that already made its message.
func insertMessage(ctx context.Context, tx *db.Tx, ws string, m Message, rid *string) (bool, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO incident_messages (id,workspace_id,incident_id,text,rid,created) VALUES (?,?,?,?,?,?)
 ON CONFLICT (workspace_id,rid) DO NOTHING`, m.ID, ws, m.incident, m.Text, rid, m.Created)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func deleteMessage(ctx context.Context, tx *db.Tx, ws, incident, id string) error {
	result, err := tx.ExecContext(ctx, "DELETE FROM incident_messages WHERE workspace_id=? AND incident_id=? AND id=?", ws, incident, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return db.ErrNotFound
}

// purge deletes the pages and messages of a workspace whose purge is due (S21-RET-1).
func purge(ctx context.Context, tx *db.Tx, ws string, now int64) error {
	for _, table := range []string{"status_pages", "incident_messages"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+` WHERE workspace_id=? AND EXISTS(SELECT 1 FROM workspaces
 WHERE id=workspace_id AND status='deleted' AND purged_ms IS NULL AND purge_at<=?)`, ws, now); err != nil {
			return err
		}
	}
	return nil
}
