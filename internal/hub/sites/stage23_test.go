package sites

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

func withConditions(t *testing.T, method, conditions string) (Site, error) {
	t.Helper()
	site, _, _, err := validateSite(testFields(t, `{"url":"https://example.com","method":"`+method+`","conditions":`+conditions+`}`),
		Site{}, "", nil, true, rawRules(false))
	return site, err
}

func TestS23_VAL_1_S23_VAL_2_S23_VAL_3_S23_VAL_4_Conditions(t *testing.T) {
	t.Parallel()
	site, err := withConditions(t, "GET", `[
 {"source":"json","name":" $.data['a.b'] ","op":"equals","value":""},
 {"source":"json","name":"n","op":"greater","value":" 1.5e3 "},
 {"source":"json","name":"x","op":"not_exists"},
 {"source":"header","name":"Content-Length","op":"contains","value":" 1 "},
 {"source":"body","op":"not_contains","value":" error "}]`)
	want := []probe.Condition{
		{Source: "json", Name: `data["a.b"]`, Op: "equals"},
		{Source: "json", Name: "n", Op: "greater", Value: "1.5e3"},
		{Source: "json", Name: "x", Op: "not_exists"},
		{Source: "header", Name: "Content-Length", Op: "contains", Value: "1"},
		{Source: "body", Op: "not_contains", Value: " error "},
	}
	if err != nil || !slices.Equal(site.Conditions, want) {
		t.Fatalf("conditions = %+v, %v", site.Conditions, err)
	}
	long := strings.Repeat("a", 201)
	for _, tc := range []struct{ method, condition, field, code string }{
		{"GET", `{"source":"regexp","op":"equals"}`, "source", "invalid"},
		{"GET", `{"source":"json","name":"a","op":"matches","value":"b"}`, "op", "invalid"},
		{"GET", `{"source":"header","name":"A","op":"not_equals","value":"b"}`, "op", "invalid"},
		{"GET", `{"source":"body","op":"equals","value":"b"}`, "op", "invalid"},
		{"GET", `{"source":"body","name":"a","op":"contains","value":"b"}`, "name", "not_allowed"},
		{"GET", `{"source":"json","name":" ","op":"exists"}`, "name", "required"},
		{"GET", `{"source":"json","name":"a[*]","op":"exists"}`, "name", "invalid"},
		{"GET", `{"source":"json","name":"` + long + `","op":"exists"}`, "name", "too_long"},
		{"GET", `{"source":"header","name":"A B","op":"exists"}`, "name", "invalid"},
		{"GET", `{"source":"json","name":"a","op":"contains"}`, "value", "required"},
		{"GET", `{"source":"header","name":"A","op":"equals","value":" "}`, "value", "required"},
		{"GET", `{"source":"body","op":"contains","value":""}`, "value", "required"},
		{"GET", `{"source":"json","name":"a","op":"less","value":"ten"}`, "value", "invalid"},
		{"GET", `{"source":"json","name":"a","op":"less","value":""}`, "value", "required"},
		{"GET", `{"source":"json","name":"a","op":"equals","value":"` + long + `"}`, "value", "too_long"},
		{"GET", `{"source":"json","name":"a","op":"exists","value":"b"}`, "value", "not_allowed"},
		{"HEAD", `{"source":"json","name":"a","op":"exists"}`, "source", "not_allowed"},
		{"HEAD", `{"source":"body","op":"contains","value":"a"}`, "source", "not_allowed"},
	} {
		_, err := withConditions(t, tc.method, `[{"source":"header","name":"X-A","op":"exists"},`+tc.condition+`]`)
		if got := fieldCode(err, "conditions.1."+tc.field); got != tc.code || fieldCode(err, "conditions.0.source") != "" {
			t.Errorf("%s %s: %s = %q, want %q (%v)", tc.method, tc.condition, tc.field, got, tc.code, err)
		}
	}
	if _, err := withConditions(t, "GET", `[{"source":"json","name":"a","op":"equals","val":"b"}]`); fieldCode(err, "conditions") != "invalid" {
		t.Errorf("a misspelled key: %v", err)
	}
	one := `{"source":"json","name":"a","op":"equals","value":"b"}`
	if _, err := withConditions(t, "GET", "["+strings.Repeat(one+",", 9)+one+"]"); err != nil {
		t.Errorf("ten conditions: %v", err)
	}
	if _, err := withConditions(t, "GET", "["+strings.Repeat(one+",", 10)+one+"]"); fieldCode(err, "conditions") != "too_long" {
		t.Errorf("eleven conditions: %v", err)
	}
	escaped := `{"source":"json","name":"a","op":"equals","value":"` + strings.Repeat("<", 200) + `"}`
	if _, err := withConditions(t, "GET", "["+strings.Repeat(escaped+",", 9)+escaped+"]"); fieldCode(err, "conditions") != "too_long" {
		t.Errorf("conditions over the stored size: %v", err)
	}
	for _, base := range []string{`"type":"tcp","host":"example.com","port":1`, `"type":"ping","host":"example.com"`, `"type":"dns","host":"example.com","dns_type":"A","dns_mode":"absent"`} {
		_, _, _, err := validateSite(testFields(t, `{`+base+`,"conditions":[]}`), Site{}, "", nil, true, rawRules(false))
		if fieldCode(err, "conditions") != "not_allowed" {
			t.Errorf("%s with conditions: %v", base, err)
		}
	}
}

func TestS23_VAL_1_S23_RUN_1_PatchReplacesTheListAndRunsAtOnce(t *testing.T) {
	t.Parallel()
	stored := validSiteDefaults()
	stored.URL, stored.Name = "https://example.com", "Shop"
	stored.Conditions = []probe.Condition{{Source: "header", Name: "X-A", Op: "exists"}, {Source: "json", Name: "a", Op: "equals", Value: "b"}}
	before := slices.Clone(stored.Conditions)
	for text, want := range map[string]bool{
		`{"name":"Renamed"}`: false,
		`{"conditions":[{"source":"header","name":"X-A","op":"exists"},{"source":"json","name":"a","op":"equals","value":"b"}]}`: false,
		`{"conditions":[{"source":"body","op":"contains","value":"c"}]}`:                                                         true,
		`{"conditions":[]}`: true,
	} {
		site, _, _, err := validateSite(testFields(t, text), stored, stored.URL, nil, false, rawRules(false))
		if err != nil || targetChanged(stored, site) != want {
			t.Errorf("%s: changed = %v, %v", text, targetChanged(stored, site), err)
		}
		if !slices.Equal(stored.Conditions, before) {
			t.Fatalf("%s wrote into the stored conditions: %+v", text, stored.Conditions)
		}
	}
	// A HEAD check cannot keep a condition on the body it no longer gets.
	if _, _, _, err := validateSite(testFields(t, `{"method":"HEAD"}`), stored, stored.URL, nil, false, rawRules(false)); fieldCode(err, "conditions.1.source") != "not_allowed" {
		t.Errorf("a stored JSON condition with HEAD: %v", err)
	}
	database := storedTCP()
	moved, _, _, err := validateSite(testFields(t, `{"port":5433}`), database, "", nil, false, rawRules(false))
	if err != nil || *moved.Port != 5433 || *database.Port != 5432 || !targetChanged(database, moved) {
		t.Errorf("a changed port: %v to %v, %v", *database.Port, *moved.Port, err)
	}
}

func TestS23_MIG_1_S23_VAL_1_StoresConditions(t *testing.T) {
	t.Parallel()
	d, _ := fixtureWriter(t)
	ctx := t.Context()
	site := validSiteDefaults()
	site.ID, site.URL, site.Name = "conditions", "https://example.com", "Shop"
	site.bodyEnvelope = "sealed"
	site.Conditions = []probe.Condition{{Source: "json", Name: `a["<b>"]`, Op: "equals", Value: "ё"}}
	stored := func(want []probe.Condition) {
		t.Helper()
		got, err := readSite(ctx, d.Reader(), "one", site.ID)
		if err != nil || got.Conditions == nil || !slices.Equal(got.Conditions, want) {
			t.Fatalf("stored %+v, %v", got.Conditions, err)
		}
	}
	if err := d.Write(ctx, func(tx *db.Tx) error { return insertSite(ctx, tx, "one", site) }); err != nil {
		t.Fatal(err)
	}
	stored(site.Conditions)
	list, err := siteRows(ctx, d.Reader(), "one")
	if i := slices.IndexFunc(list, func(s Site) bool { return s.ID == site.ID }); err != nil || i < 0 ||
		!slices.Equal(list[i].Conditions, site.Conditions) || list[i].bodyEnvelope != "" {
		t.Fatalf("the list: %+v, %v", list, err)
	}
	site.Conditions = nil
	if err := d.Write(ctx, func(tx *db.Tx) error { return updateSite(ctx, tx, "one", site) }); err != nil {
		t.Fatal(err)
	}
	stored([]probe.Condition{})
	if encoded, err := json.Marshal(site); err != nil || strings.Contains(string(encoded), "sealed") {
		t.Fatalf("site as JSON: %s, %v", encoded, err)
	}
}

func TestS23_WRN_1_S23_WRN_3_WarnDays(t *testing.T) {
	t.Parallel()
	seven := 7
	for _, tc := range []struct {
		value, code string
		stored      *int
	}{
		{"30", "", nil},
		{"365", "", nil},
		{"null", "", &seven},
		{"4", "", nil},
		{"3", "out_of_range", nil},
		{"0", "out_of_range", nil},
		{"-1", "out_of_range", nil},
		{"366", "out_of_range", nil},
		{`"30"`, "invalid", nil},
		{"1.5", "invalid", nil},
	} {
		target := SSLTarget{ID: "t", Enabled: true, AutoCreated: true, WarnDays: tc.stored}
		got, _, err := validateTarget(testFields(t, `{"warn_days":`+tc.value+`}`), target, false, rawRules(false).now, 3, guard().Allows, rawRules(false).policy)
		if fieldCode(err, "warn_days") != tc.code {
			t.Errorf("%s: %v, want %q", tc.value, err, tc.code)
		}
		if tc.code == "" && (tc.value == "null") != (got.WarnDays == nil) || got.WarnDays != nil && strconv.Itoa(*got.WarnDays) != tc.value {
			t.Errorf("%s: warn days = %v", tc.value, got.WarnDays)
		}
		if seven != 7 {
			t.Fatal("the stored value changed")
		}
	}
	// The common critical threshold rose above the stored value: other fields can still be saved.
	target := SSLTarget{ID: "t", Enabled: true, WarnDays: &seven}
	if _, _, err := validateTarget(testFields(t, `{"enabled":false,"warn_days":7}`), target, false, rawRules(false).now, 10, guard().Allows, rawRules(false).policy); err != nil {
		t.Errorf("an unchanged value: %v", err)
	}
	cfg := settings.Settings{SSLWarnD: 14, SSLCritD: 3}
	if got := []int{warnDays(SSLTarget{}, cfg), warnDays(target, cfg), warnDays(target, settings.Settings{SSLWarnD: 14, SSLCritD: 10})}; !slices.Equal(got, []int{14, 7, 10}) {
		t.Errorf("effective warning days = %v", got)
	}
}
