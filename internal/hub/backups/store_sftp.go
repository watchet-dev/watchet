package backups

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// sshKey is the key pair a workspace installs before the change that uses it applies (S19-TGT-3).
type sshKey struct{ public, sealed string }

func waitingSSHKey(ctx context.Context, q db.Querier, workspace string) (sshKey, error) {
	var k sshKey
	err := q.QueryRowContext(ctx, `SELECT public_key,private_key FROM backup_ssh_keys WHERE id=?`, workspace).Scan(&k.public, &k.sealed)
	return k, storeError(err)
}

func insertSSHKey(ctx context.Context, tx *db.Tx, workspace string, k sshKey) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO backup_ssh_keys(id,public_key,private_key,created_ms) VALUES(?,?,?,?)
ON CONFLICT(id) DO NOTHING`, workspace, k.public, k.sealed, tx.Now().UnixMilli())
	return err
}

func deleteSSHKey(ctx context.Context, tx *db.Tx, workspace string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM backup_ssh_keys WHERE id=?`, workspace)
	return err
}

// deleteUsedSSHKey forgets the waiting key once a storage uses it.
func deleteUsedSSHKey(ctx context.Context, tx *db.Tx, workspace, public string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM backup_ssh_keys WHERE id=? AND public_key=?`, workspace, public)
	return err
}

func writeTargetLogin(ctx context.Context, tx *db.Tx, id string, in TargetInput, sealed string) error {
	res, err := tx.ExecContext(ctx, `UPDATE backup_targets SET auth=?,host_key=?,public_key=?,secret_key=?,updated=?
WHERE id=? AND kind='sftp' AND state IN ('active','retired')`, in.Auth, in.HostKey, in.publicKey, sealed, tx.Now().UnixMilli(), id)
	return changed(res, err)
}

// writeTargetSpace records what a server tells of its disk; nil values mean that it tells nothing (S19-SPC-1).
func writeTargetSpace(ctx context.Context, tx *db.Tx, id string, free, total *int64) error {
	now := tx.Now().UnixMilli()
	_, err := tx.ExecContext(ctx, `UPDATE backup_targets SET free_bytes=?,total_bytes=?,space_ms=?,updated=?
WHERE id=? AND kind='sftp'`, free, total, now, now, id)
	return err
}

// activeServers lists the current SFTP storages of working workspaces.
func activeServers(ctx context.Context, q db.Querier) ([]Target, error) {
	return targetsWhere(ctx, q, `JOIN workspaces w ON w.id=t.workspace_id
WHERE t.state='active' AND t.kind='sftp' AND w.status='active' ORDER BY t.id`)
}
