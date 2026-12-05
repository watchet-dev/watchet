package alerting

import (
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

func TestS3_ENG_1_EffectiveRules(t *testing.T) {
	t.Parallel()
	e, d, _ := fixture(t)
	ctx := t.Context()
	if err := e.RegisterSource("fixture", nil); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"cpu", "mem", "disk", "swap"} {
		if err := e.RegisterKind(KindSpec{
			Name: kind, SourceType: "fixture", Severity: Warning,
			Threshold: 75, DurationS: 90, DefaultOn: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := workspaces.Create(ctx, tx, "ws", "Workspace", "ws"); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO alert_rules
 (id,workspace_id,name,kind,target_type,target_id,threshold,duration_s,enabled,created,updated) VALUES
 ('global-cpu','ws','CPU','cpu','fixture','',80,100,1,1,1),
 ('server-cpu','ws','CPU','cpu','fixture','server',70,110,0,1,1),
 ('global-mem','ws','Mem','mem','fixture','',85,120,1,1,1),
 ('other-mem','ws','Mem','mem','fixture','other',65,150,0,1,1),
 ('server-swap','ws','Swap','swap','fixture','server',95,40,1,1,1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rules, err := e.EffectiveRules(ctx, d.Reader(), "ws", "fixture", "server", []string{"cpu", "mem", "disk", "swap"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]RuleView{
		"cpu":  {ID: "server-cpu", Threshold: 70, DurationS: 110, Override: true},
		"mem":  {ID: "global-mem", Threshold: 85, DurationS: 120, Enabled: true},
		"disk": {Threshold: 75, DurationS: 90, Enabled: true},
		"swap": {ID: "server-swap", Threshold: 95, DurationS: 40, Enabled: true, Override: true},
	}
	for kind, expect := range want {
		if got := rules[kind]; got != expect {
			t.Errorf("%s rule = %+v, want %+v", kind, got, expect)
		}
	}
	for _, kind := range []string{"unknown", "hub_health"} {
		if _, err := e.EffectiveRules(ctx, d.Reader(), "ws", "fixture", "server", []string{kind}); err == nil {
			t.Errorf("accepted %q for fixture", kind)
		}
	}
}

func TestS3_ENG_1_OpenDetails(t *testing.T) {
	t.Parallel()
	e, d, _ := fixture(t)
	ctx := t.Context()
	if err := e.RegisterSource("server", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.RegisterKind(KindSpec{Name: "disk", SourceType: "server", Severity: Warning, DefaultOn: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for _, ws := range []string{"one", "two"} {
			if err := workspaces.Create(ctx, tx, ws, ws, ws); err != nil {
				return err
			}
		}
		for _, test := range []struct {
			ws, id, detail string
			resolved       bool
		}{
			{"one", "fixture", "/data", false},
			{"one", "fixture", "/old", true},
			{"one", "other", "/foreign", false},
			{"two", "fixture", "/workspace", false},
		} {
			ev := Event{
				WorkspaceID: test.ws, SourceType: "server", SourceID: test.id, DetailID: test.detail, SourceName: "Fixture",
				Kind: "disk", Severity: Warning, Reason: "full", URL: "/w/" + test.ws + "/servers/" + test.id, At: tx.Now(),
			}
			if err := e.Open(ctx, tx, ev); err != nil {
				return err
			}
			if test.resolved {
				if err := e.Resolve(ctx, tx, ev); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := OpenDetails(ctx, d.Reader(), "one", "server", "fixture")
	if err != nil || len(got) != 1 || got[0].Kind != "disk" || got[0].DetailID != "/data" {
		t.Fatal(got, err)
	}
}
