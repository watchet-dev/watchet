package db

import (
	"path/filepath"
	"testing"
)

func TestS23_MIG_1_ConditionsUpgrade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := migrationDB(t, filepath.Join(dir, "watchet.db"), nil)
	ctx := t.Context()
	if err := d.migrateTo(ctx, 39); err != nil {
		t.Fatal(err)
	}
	insert := func(columns, values string) error {
		return d.Write(ctx, func(tx *Tx) error {
			return execSQL(ctx, tx, "INSERT INTO sites (id,workspace_id,name,check_ssl,created,updated,"+columns+") VALUES ("+values+")")
		})
	}
	if err := d.Write(ctx, func(tx *Tx) error {
		return execSQL(ctx, tx, "INSERT INTO workspaces (id,name,slug,created,updated) VALUES ('ws','Team','team',1,1)")
	}); err != nil {
		t.Fatal(err)
	}
	if err := insert("url,keyword", "'old','ws','Shop',0,1,1,'https://example.test','ok'"); err != nil {
		t.Fatal(err)
	}
	if result, err := d.Migrate(ctx, dir, "stage23"); err != nil || result.From != 39 {
		t.Fatalf("upgrade = %+v, %v", result, err)
	}
	var keyword, conditions string
	if err := d.Reader().QueryRowContext(ctx, "SELECT keyword,conditions FROM sites WHERE id='old'").Scan(&keyword, &conditions); err != nil || keyword != "ok" || conditions != "[]" {
		t.Fatalf("upgraded site: %q %q, %v", keyword, conditions, err)
	}
	const http = "'https://example.test',"
	if err := insert("url,conditions", "'new','ws','New',0,1,1,"+http+`'[{"source":"body"}]'`); err != nil {
		t.Errorf("a list of conditions: %v", err)
	}
	for name, err := range map[string]error{
		"no JSON":     insert("url,conditions", "'a','ws','A',0,1,1,"+http+"'x'"),
		"no array":    insert("url,conditions", "'a','ws','A',0,1,1,"+http+"'{}'"),
		"eleven":      insert("url,conditions", "'a','ws','A',0,1,1,"+http+"'[1,2,3,4,5,6,7,8,9,10,11]'"),
		"a TCP check": insert("type,host,port,check_domain,conditions", "'a','ws','A',0,1,1,'tcp','example.test',1,0,'[1]'"),
	} {
		if err == nil {
			t.Errorf("stored conditions with %s", name)
		}
	}
}
