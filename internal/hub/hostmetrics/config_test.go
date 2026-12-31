package hostmetrics

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/servers"
)

func TestS3_CFG_1_MetricsFieldLimits(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		field string
		value string
	}{
		{"docker_enabled", `1`},
		{"docker_alert_removed", `null`},
		{"docker_history", `1`},
		{"sample_interval_s", `4`},
		{"sample_interval_s", `61`},
		{"send_interval_s", `9`},
		{"send_interval_s", `301`},
		{"disk_interval_s", `9`},
		{"disk_interval_s", `3601`},
		{"mounts_exclude", `null`},
		{"mounts_exclude", `[""]`},
		{"mounts_exclude", `["relative"]`},
		{"mounts_exclude", `["/["]`},
		{"mounts_exclude", `["/a","/a"]`},
		{"mounts_exclude", `["/` + strings.Repeat("é", 64) + `"]`},
		{"nic_exclude", `["a[b]"]`},
		{"nic_exclude", `["eth*","eth*"]`},
		{"nic_exclude", `["` + strings.Repeat("x", 33) + `"]`},
	} {
		t.Run(test.field+"/"+test.value, func(t *testing.T) {
			_, err := validateField(test.field, json.RawMessage(test.value))
			var details *httpx.Error
			if !errors.As(err, &details) || details.Code != "validation" || details.Status != 400 || details.Fields[test.field].Code == "" {
				t.Fatalf("validation details = %v", err)
			}
		})
	}

	mounts := make([]string, 20)
	nics := make([]string, 20)
	for i := range mounts {
		mounts[i] = fmt.Sprintf("/%02d%s", i, strings.Repeat("x", 125))
		nics[i] = fmt.Sprintf("%02d%s", i, strings.Repeat("x", 30))
	}
	for _, test := range []struct {
		field    string
		items    []string
		atLimit  string
		tooLarge string
		size     int
	}{
		{"mounts_exclude", mounts, "/00" + strings.Repeat("<", 15) + strings.Repeat("x", 110), "/00" + strings.Repeat("<", 16) + strings.Repeat("x", 109), 2696},
		{"nic_exclude", nics, nics[0][1:], nics[0], 700},
	} {
		values := append([]string(nil), test.items...)
		values[0] = test.atLimit
		raw, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		got, err := validateField(test.field, raw)
		encoded, ok := got.(string)
		if err != nil || !ok || len(encoded) != test.size {
			t.Fatalf("%s near the size limit: length %d, error %v", test.field, len(encoded), err)
		}
		values[0] = test.tooLarge
		raw, err = json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := validateField(test.field, raw); err == nil {
			t.Fatalf("%s accepted %d bytes", test.field, len(raw))
		}
	}
}

func TestS3_CFG_2_AgentSection(t *testing.T) {
	t.Parallel()
	d := storeDB(t)
	ctx := t.Context()
	scope := serverScope{workspace: "one", id: "metrics"}
	if err := d.Write(ctx, func(tx *db.Tx) error { return addStoreServer(tx.Context(), tx, scope) }); err != nil {
		t.Fatal(err)
	}
	row, err := readServer(ctx, d.Reader(), scope)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(row.agentConfig())
	const want = `{"sample_interval_s":10,"send_interval_s":30,"disk_interval_s":60,"docker":false,"mounts_exclude":["/boot","/boot/*","/snap/*"],"nic_exclude":["lo","veth*","docker*","br-*"]}`
	if err != nil || string(got) != want {
		t.Fatalf("agent config = %s, %v", got, err)
	}
	set := metricsFieldSet()
	if want := []string{
		"status", "status_since_ms", "last_sample_ms", "docker_enabled", "docker_alert_removed",
		"docker_history", "sample_interval_s", "send_interval_s", "disk_interval_s", "mounts_exclude", "nic_exclude",
	}; set.Name != "metrics" ||
		!slices.Equal(want, set.Columns) || !slices.Equal(want[3:], set.Writable) {
		t.Fatalf("metrics fields = %+v", set)
	}
}

func TestS3_CFG_1_ServerViewFieldTypes(t *testing.T) {
	d, s, _, c := fixtureIngest(t, false)
	sv := servers.New(d, c, s.alerts, nil, func() string { return "" }, "")
	if err := sv.RegisterFields(metricsFieldSet()); err != nil {
		t.Fatal(err)
	}
	item, err := sv.Get(t.Context(), d.Reader(), "one", "server")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		Mounts  []string `json:"mounts_exclude"`
		NICs    []string `json:"nic_exclude"`
		Docker  *bool    `json:"docker_enabled"`
		Removed *bool    `json:"docker_alert_removed"`
		History *bool    `json:"docker_history"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatalf("server view %s: %v", raw, err)
	}
	if !slices.Equal(view.Mounts, []string{"/boot", "/boot/*", "/snap/*"}) || !slices.Contains(view.NICs, "lo") ||
		view.Docker == nil || *view.Docker || view.Removed == nil || *view.Removed ||
		view.History == nil || *view.History {
		t.Fatalf("pattern fields = %+v", view)
	}
}
