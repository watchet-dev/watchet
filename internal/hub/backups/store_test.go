package backups

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS5_DB_2_WorkspaceStoreReads(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	database, err := db.Open(ctx, db.Options{
		Path: filepath.Join(dir, "watchet.db"), Clock: clock.NewFake(time.Unix(1, 0)),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	if _, err := database.Migrate(ctx, dir, "test"); err != nil {
		t.Fatal(err)
	}
	if err := database.Write(ctx, func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO workspaces(id,name,slug,created,updated) VALUES ('ws','Workspace','ws',1,1),('other','Other','other',1,1);
INSERT INTO servers(id,workspace_id,name,created,updated) VALUES ('s','ws','Server',1,1);
INSERT INTO backup_repos(id,workspace_id,server_id,server_name,location,created_ms,updated)
VALUES ('repo','ws','s','Server','restic/s',1,1);
INSERT INTO backup_sources(id,server_id,name,type,created,updated) VALUES ('src','s','db','sqlite',1,1);
INSERT INTO backup_jobs(id,source_id,schedule_from_ms,created,updated) VALUES ('job','src',1,1,1);
INSERT INTO backup_runs(id,job_id,trigger,command_id,created_ms) VALUES ('run','job','manual','cmd',1);
INSERT INTO backup_snapshots(repo_id,snapshot_id,short_id,source_name,file_name,time_ms,received_ms,size_bytes)
VALUES ('repo',printf('%064d',0),'00000000','db','db.sql',1,1,0);
INSERT INTO backup_read_tokens(id,repo_id,token_hash,created_ms,expires_ms) VALUES ('token','repo',zeroblob(32),1,2);`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	reader := database.Reader()
	for _, tc := range []struct {
		want string
		read func(ws string) (string, error)
	}{
		{"repo", func(ws string) (string, error) {
			row, err := ReadRepo(ctx, reader, ws, "repo")
			return row.ID, err
		}},
		{"src", func(ws string) (string, error) {
			row, err := ReadSource(ctx, reader, ws, "src")
			return row.ID, err
		}},
		{"job", func(ws string) (string, error) {
			row, err := ReadJob(ctx, reader, ws, "job")
			return row.ID, err
		}},
		{"run", func(ws string) (string, error) {
			row, err := ReadRun(ctx, reader, ws, "run")
			return row.ID, err
		}},
		{"00000000", func(ws string) (string, error) {
			row, err := ReadSnapshot(ctx, reader, ws, "repo", "0000000000000000000000000000000000000000000000000000000000000000")
			return row.ShortID, err
		}},
		{"token", func(ws string) (string, error) {
			row, err := ReadToken(ctx, reader, ws, "token")
			return row.ID, err
		}},
	} {
		t.Run(tc.want, func(t *testing.T) {
			if id, err := tc.read("ws"); err != nil || id != tc.want {
				t.Fatalf("own workspace: %q, %v", id, err)
			}
			if id, err := tc.read("other"); !errors.Is(err, db.ErrNotFound) || id != "" {
				t.Fatalf("other workspace: %q, %v", id, err)
			}
		})
	}
}
