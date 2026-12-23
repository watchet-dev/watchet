package db

import (
	"path/filepath"
	"testing"
)

// TestS19_MIG_1_SFTPTargetsUpgrade upgrades a workspace's bucket and its hub target with the repository that names the
// bucket: every value stays, the reference holds, and an SFTP server can be stored next to them.
func TestS19_MIG_1_SFTPTargetsUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 33); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO workspaces (id, name, slug, created, updated) VALUES ('ws', 'Team', 'team', 1, 1), ('two', 'Two', 'two', 1, 1);
INSERT INTO servers(id,workspace_id,name,created,updated) VALUES ('s','ws','Server',1,1);
INSERT INTO backup_targets(id,workspace_id,kind,name,endpoint,region,bucket,prefix,path_style,access_key_id,secret_key,versioning,
state,proposed_by,proposed_ms,approved_by,approved_ms,effective_ms,applied_ms,apply_error,apply_error_ms,updated)
VALUES ('bucket','ws','bucket','Off-site','https://s3.example.com','eu','dumps','p/',0,'KEY','sealed','Enabled','active','ann',1,'bob',2,3,4,'',NULL,5),
       ('hub','ws','hub','','','','','',1,'',NULL,'','approved','ann',6,'bob',7,8,NULL,'old_denied',9,10);
INSERT INTO backup_repos(id,workspace_id,server_id,server_name,target_id,storage,location,created_ms,updated)
VALUES ('repo','ws','s','Server','bucket','bucket','repo',1,1);`)
	}); err != nil {
		t.Fatal(err)
	}
	result, err := d.Migrate(ctx, dir, "stage19")
	if err != nil || result.From != 33 || result.To != latestMigration(t) {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, `
INSERT INTO backup_targets(id,workspace_id,kind,name,host,port,username,path,auth,host_key,secret_key,free_bytes,total_bytes,
space_ms,state,proposed_by,proposed_ms,updated)
VALUES ('sftp','two','sftp','NAS','nas.example.com',22,'backup','dumps','password','ssh-ed25519 AAAA','sealed',1,2,3,'proposed','ann',1,1);
INSERT INTO backup_ssh_keys(id,public_key,private_key,created_ms) VALUES ('two','ssh-ed25519 AAAA','sealed',1);`)
	}); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{
		`backup_targets WHERE id='bucket' AND workspace_id='ws' AND kind='bucket' AND name='Off-site' AND endpoint='https://s3.example.com'
			AND region='eu' AND bucket='dumps' AND prefix='p/' AND path_style=0 AND access_key_id='KEY' AND secret_key='sealed'
			AND versioning='Enabled' AND state='active' AND proposed_by='ann' AND approved_by='bob' AND approved_ms=2 AND effective_ms=3
			AND applied_ms=4 AND updated=5 AND host='' AND port=0 AND free_bytes IS NULL`,
		"backup_targets WHERE id='hub' AND kind='hub' AND state='approved' AND apply_error='old_denied' AND apply_error_ms=9",
		"backup_repos r JOIN backup_targets t ON t.id=r.target_id WHERE r.id='repo' AND t.id='bucket'",
	} {
		var n int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM "+where).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: %d rows, %v", where, n, err)
		}
	}
	for name, statement := range map[string]string{
		"a server without a host key": `UPDATE backup_targets SET host_key='' WHERE id='sftp'`,
		"a bucket with a host":        `UPDATE backup_targets SET host='nas.example.com' WHERE id='bucket'`,
		"a second pending change":     `INSERT INTO backup_targets(id,workspace_id,kind,state,proposed_by,proposed_ms,updated) VALUES ('x','ws','hub','proposed','ann',1,1)`,
		"a repository of no target":   `UPDATE backup_repos SET target_id='missing' WHERE id='repo'`,
	} {
		if err := d.Write(ctx, func(tx *Tx) error { return execSQL(ctx, tx, statement) }); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
}
