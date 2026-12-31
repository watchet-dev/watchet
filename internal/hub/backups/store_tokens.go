package backups

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func resolveReadGrant(ctx context.Context, q db.Querier, id string) (readGrant, error) {
	var grant readGrant
	err := q.QueryRowContext(ctx, `
SELECT t.id,t.token_hash,t.expires_ms,t.as_of_ms,t.last_used_ms,
       r.id,r.workspace_id,r.server_id,r.server_name,w.slug,r.workspace_purged_ms IS NOT NULL,
       r.initialized_ms,r.archived_ms IS NOT NULL,`+placeColumns+`,
       t.user_id IS NULL OR (w.status='active' AND r.workspace_purged_ms IS NULL AND EXISTS(
           SELECT 1 FROM users u JOIN workspace_members m ON m.user_id=u.id
           WHERE u.id=t.user_id AND u.disabled=0 AND m.workspace_id=r.workspace_id
             AND (m.role='owner' OR m.role='developer' AND EXISTS(
                 SELECT 1 FROM json_each(m.permissions) WHERE value='backups.restore'))
       ))
FROM backup_read_tokens t JOIN backup_repos r ON r.id=t.repo_id JOIN workspaces w ON w.id=r.workspace_id
WHERE t.id=?`, id).Scan(append(append([]any{
		&grant.id, &grant.hash, &grant.expiresMS, &grant.asOfMS, &grant.lastUsedMS,
		&grant.repo.id, &grant.repo.workspace, &grant.repo.server, &grant.repo.name, &grant.repo.slug, &grant.repo.purged,
		&grant.repo.initializedMS, &grant.repo.archived,
	}, grant.repo.place.fields()...), &grant.allowed)...)
	return grant, storeError(err)
}

func insertReadToken(ctx context.Context, tx *db.Tx, id, repoID string, userID *string, hash []byte, now, expires int64, asOf *int64) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO backup_read_tokens(id,repo_id,user_id,token_hash,created_ms,expires_ms,as_of_ms)
VALUES(?,?,?,?,?,?,?)`, id, repoID, userID, hash, now, expires, asOf)
	return err
}

// touchReadToken records a use and extends the token by an hour from it, up to a day from its issue (S5-TOK-2).
func touchReadToken(ctx context.Context, tx *db.Tx, id string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `
UPDATE backup_read_tokens SET last_used_ms=?,expires_ms=max(expires_ms,min(created_ms+?,?))
WHERE id=? AND (last_used_ms IS NULL OR last_used_ms<=?)`,
		now.UnixMilli(), readTokenLongest.Milliseconds(), now.Add(readTokenLifetime).UnixMilli(), id, now.Add(-time.Minute).UnixMilli())
	return err
}
