package alerting

import (
	"maps"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func TestS23_WRN_2_S23_WRN_4_ThresholdOfOneSource(t *testing.T) {
	t.Parallel()
	e, d, _ := fixture(t)
	ctx := t.Context()
	if err := e.RegisterSource("fixture", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.RegisterKind(KindSpec{Name: "expiry", SourceType: "fixture", Severity: Warning, DefaultOn: true}); err != nil {
		t.Fatal(err)
	}
	write := func(fn func(tx *db.Tx) error) {
		t.Helper()
		if err := d.Write(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx *db.Tx) error {
		if err := workspaces.Create(ctx, tx, "ws", "Workspace", "ws"); err != nil {
			return err
		}
		if err := workspaces.Create(ctx, tx, "other", "Other", "other"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO alert_rules
 (id,workspace_id,name,kind,target_type,target_id,threshold,duration_s,repeat_s,enabled,created,updated) VALUES
 ('global','ws','Expiry','expiry','fixture','',0,0,3600,1,1,1), ('other','other','Expiry','expiry','fixture','a',50,0,0,1,1,1)`)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO notification_channels (id,workspace_id,name,type,config,created,updated)
 VALUES ('chat','ws','Chat','telegram','',0,0)`); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO alert_rule_channels (rule_id,channel_id) VALUES ('global','chat')")
		return err
	})
	set := func(source string, threshold float64) {
		t.Helper()
		write(func(tx *db.Tx) error { return e.SetThreshold(ctx, tx, "ws", "expiry", source, threshold) })
	}
	want := func(step string, thresholds map[string]float64, rules int) {
		t.Helper()
		got, err := Thresholds(ctx, d.Reader(), "ws", "expiry")
		if err != nil || !maps.Equal(got, thresholds) {
			t.Fatalf("%s: thresholds %v, %v; want %v", step, got, err, thresholds)
		}
		var stored int
		if err := d.Reader().QueryRowContext(ctx, "SELECT count(*) FROM alert_rules WHERE workspace_id='ws'").Scan(&stored); err != nil || stored != rules {
			t.Fatalf("%s: %d rules, %v; want %d", step, stored, err, rules)
		}
	}
	set("a", 30)
	set("a", 30)
	set("b", 20)
	want("set twice", map[string]float64{"a": 30, "b": 20}, 3)
	view, err := e.EffectiveRules(ctx, d.Reader(), "ws", "fixture", "a", []string{"expiry"})
	if got := view["expiry"]; err != nil || !got.Override || !got.Enabled || got.Threshold != 30 {
		t.Fatalf("override = %+v, %v", got, err)
	}
	copied := func(rule string) (channels, repeat int) {
		t.Helper()
		if err := d.Reader().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM alert_rule_channels WHERE rule_id=r.id AND channel_id='chat'),repeat_s
 FROM alert_rules r WHERE id=?`, rule).Scan(&channels, &repeat); err != nil {
			t.Fatal(err)
		}
		return channels, repeat
	}
	if channels, repeat := copied(view["expiry"].ID); channels != 1 || repeat != 3600 {
		t.Fatalf("the override took %d channels, repeat %d", channels, repeat)
	}
	write(func(tx *db.Tx) error {
		return e.Open(ctx, tx, Event{WorkspaceID: "ws", SourceType: "fixture", SourceID: "a", SourceName: "A", Kind: "expiry", Severity: Warning, Reason: "soon", URL: "/w/ws/"})
	})
	set("a", 0)
	want("taken back", map[string]float64{"b": 20}, 2)
	var rule string
	if err := d.Reader().QueryRowContext(ctx, "SELECT rule_id FROM incidents WHERE source_id='a'").Scan(&rule); err != nil || rule != "global" {
		t.Fatalf("the open incident has the rule %q, %v", rule, err)
	}
	set("a", 0)
	want("taken back twice", map[string]float64{"b": 20}, 2)
	// An override that says something of its own stays, without the threshold.
	write(func(tx *db.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE alert_rules SET enabled=0 WHERE target_id='b'")
		return err
	})
	set("b", 0)
	want("a muted override", map[string]float64{}, 2)
	write(func(tx *db.Tx) error { return DropOverride(ctx, tx, "ws", "expiry", "b") })
	want("the source is gone", map[string]float64{}, 1)
	if other, err := Thresholds(ctx, d.Reader(), "other", "expiry"); err != nil || other["a"] != 50 {
		t.Fatalf("another workspace: %v, %v", other, err)
	}
}
