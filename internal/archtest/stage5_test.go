package archtest

import (
	"os"
	"testing"
	"testing/fstest"
)

func TestS5_DB_4_BackupTableOwnership(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/sites/store.go": {Data: []byte(`package sites
const a = "UPDATE backup_repos SET used_bytes=1"
const b = "DELETE FROM backup_sources"
const c = "INSERT INTO backup_jobs VALUES (1)"
const d = "DELETE FROM backup_runs"
const e = "REPLACE INTO backup_snapshots VALUES (1)"
const f = "INSERT OR REPLACE INTO backup_read_tokens VALUES (1)"
const g = "UPDATE workspaces SET limit_backup_gb=1"
`)},
		"internal/hub/backups/store.go": {Data: []byte(`package backups; const stmt = "UPDATE backup_repos SET used_bytes=1"`)},
		"internal/hub/quota/store.go":   {Data: []byte(`package quota; const stmt = "UPDATE workspaces SET limit_backup_gb=1"`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S5-DB-4"]) != 7 {
		t.Fatalf("ownership findings = %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S5-DB-4"] {
		t.Error(finding)
	}
}

func TestS5_WIRE_2_BackupDependencyDirection(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/backups/store.go": {Data: []byte(`package backups
import _ "github.com/watchet-dev/watchet/internal/hub/backups/api"
import _ "github.com/watchet-dev/watchet/internal/hub/sites"
import _ "github.com/watchet-dev/watchet/internal/hub/hostmetrics"
import _ "github.com/watchet-dev/watchet/internal/hub/errtrack"
import _ "github.com/watchet-dev/watchet/internal/hub/db"
`)},
		"internal/agent/backup/backup.go": {Data: []byte(`package backup
import _ "github.com/watchet-dev/watchet/internal/hub/gateway"
import _ "github.com/watchet-dev/watchet/internal/proto"
`)},
		"internal/agent/backup/setup/setup.go": {Data: []byte(`package setup
import _ "github.com/watchet-dev/watchet/internal/agent/config"
`)},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S5-WIRE-2"]) != 5 {
		t.Fatalf("backup dependency findings = %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S5-WIRE-2"] {
		t.Error(finding)
	}
}
