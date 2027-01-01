package probe

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

func judge(t *testing.T, header http.Header, body io.Reader, conditions ...Condition) Result {
	t.Helper()
	r := request(t)
	r.Conditions = conditions
	return NewHTTP(clock.NewFake(time.Unix(0, 0)), testClient(func(*http.Request) (*http.Response, error) {
		response := reply(200, body)
		for name, values := range header {
			for _, value := range values {
				response.Header.Add(name, value)
			}
		}
		return response, nil
	})).Check(t.Context(), r)
}

func TestS23_VAL_2_Path(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"status":                             "status",
		"data.items[0].status":               "data.items[0].status",
		"[0].id":                             "[0].id",
		"$.data[12][3]":                      "data[12][3]",
		"$[1]":                               "[1]",
		"$ref.@type":                         "$ref.@type",
		`data["first.name"].x`:               `data["first.name"].x`,
		`data['first.name']["plain"]`:        `data["first.name"].plain`,
		`["a\"b"]`:                           `["a\"b"]`,
		`["$"].a`:                            `["$"].a`,
		`["<b>"]`:                            "<b>",
		"имя.last-check":                     "имя.last-check",
		strings.Repeat("[0]", 20):            strings.Repeat("[0]", 20),
		"[007]":                              "[7]",
		`["` + strings.Repeat("]", 3) + `"]`: `["]]]"]`,
	} {
		path, err := ParsePath(text)
		if err != nil || path.String() != want {
			t.Errorf("%s = %q, %v; want %q", text, path.String(), err, want)
		}
		if again, err := ParsePath(path.String()); err != nil || again.String() != want {
			t.Errorf("%s is not stable: %q, %v", want, again.String(), err)
		}
	}
	for _, text := range []string{
		"", "$", "$.", ".a", "a.", "a..b", "a.[0]", "a[", "a[]", "a[-1]", "a[+1]", "a[1", "a[1]b", "a[*]", "a.*", "[?(@.a==1)]",
		"a b", "a\nb", `a"b`, `["a`, `["a"`, `["a\"]`, "['a", "['a'b']", "a[1000000]", "a]", strings.Repeat("[0]", 21),
	} {
		if path, err := ParsePath(text); err == nil {
			t.Errorf("accepted %q as %q", text, path.String())
		}
	}
}

func TestS23_CHK_3_S23_CHK_4_JSONField(t *testing.T) {
	t.Parallel()
	const answer = "\ufeff" + ` { "status" : "ok", "n": 12.50, "id": 9007199254740993, "neg": -0, "on": true, "none": null, "text": "7.5",
 "a.b": {"c\u0064": "quoted \"x\""}, "list": [ {"state":"up"}, {"state":"down"} , 3, "up" ], "empty": "", "obj": {}, "none2": [],
 "twice": {"x": 1}, "twice": {"y": [1,[2,{"z":"deep"}]]}, "big": 1e400 } `
	for _, tc := range []struct {
		path, op, value string
		met             bool
	}{
		{"status", OpEquals, "ok", true},
		{"status", OpEquals, "OK", false},
		{"status", OpNotEquals, "error", true},
		{"status", OpNotEquals, "ok", false},
		{"status", OpContains, "o", true},
		{"status", OpContains, "x", false},
		{"n", OpEquals, "12.5", true},
		{"n", OpEquals, "12.50", true},
		{"n", OpNotEquals, "1.25e1", false},
		{"n", OpGreater, "12.4", true},
		{"n", OpGreater, "12.5", false},
		{"n", OpLess, "13", true},
		{"n", OpLess, "-13", false},
		{"id", OpEquals, "9007199254740993", true},
		{"id", OpEquals, "9007199254740992", false},
		{"neg", OpEquals, "0", true},
		{"on", OpEquals, "true", true},
		{"on", OpGreater, "0", false},
		{"none", OpExists, "", true},
		{"none", OpNotExists, "", false},
		{"none", OpEquals, "null", true},
		{"text", OpGreater, "7", true},
		{"text", OpEquals, "7.50", false},
		{"big", OpGreater, "1", true},
		{`["a.b"].cd`, OpEquals, `quoted "x"`, true},
		{"a.b.cd", OpExists, "", false},
		{"list[1].state", OpEquals, "down", true},
		{"list[4]", OpExists, "", false},
		{"list[0].state.x", OpExists, "", false},
		{"list", OpContains, "up", true},
		{"list", OpContains, "3.0", true},
		{"list", OpContains, "down", false},
		{"list", OpEquals, "up", false},
		{"none2", OpContains, "up", false},
		{"obj", OpExists, "", true},
		{"obj", OpNotEquals, "x", true},
		{"empty", OpEquals, "", true},
		{"twice.x", OpExists, "", false},
		{"twice.y[1][1].z", OpEquals, "deep", true},
		{"missing", OpNotExists, "", true},
		{"missing", OpNotEquals, "x", false},
		{"missing", OpEquals, "", false},
		{"status[0]", OpExists, "", false},
		{"[0]", OpExists, "", false},
	} {
		got := judge(t, nil, strings.NewReader(answer), Condition{Source: FromJSON, Name: tc.path, Op: tc.op, Value: tc.value})
		want := ""
		if !tc.met {
			want = "condition 1 not met: json " + tc.path + " " + tc.op
		}
		if got.Error != want || got.OK != tc.met {
			t.Errorf("%s %s %q: %+v, want %q", tc.path, tc.op, tc.value, got, want)
		}
	}
	top := judge(t, nil, strings.NewReader(`[{"id":1},{"id":2}]`), Condition{Source: FromJSON, Name: "[1].id", Op: OpEquals, Value: "2"})
	if !top.OK {
		t.Errorf("an array at the top: %+v", top)
	}
}

func TestS23_CHK_5_HeaderAndBody(t *testing.T) {
	t.Parallel()
	header := http.Header{"Cache-Control": {"no-store", "max-age=0"}, "X-Empty": {""}}
	for _, tc := range []struct {
		condition Condition
		met       bool
	}{
		{Condition{FromHeader, "cache-control", OpEquals, "max-age=0"}, true},
		{Condition{FromHeader, "Cache-Control", OpEquals, "Max-Age=0"}, false},
		{Condition{FromHeader, "Cache-Control", OpContains, "store"}, true},
		{Condition{FromHeader, "Cache-Control", OpContains, "public"}, false},
		{Condition{FromHeader, "X-Empty", OpExists, ""}, true},
		{Condition{FromHeader, "X-Empty", OpNotExists, ""}, false},
		{Condition{FromHeader, "X-Other", OpExists, ""}, false},
		{Condition{FromHeader, "X-Other", OpNotExists, ""}, true},
		{Condition{FromHeader, "X-Other", OpContains, "a"}, false},
		{Condition{FromBody, "", OpContains, "<h1>Shop"}, true},
		{Condition{FromBody, "", OpContains, "<h1>shop"}, false},
		{Condition{FromBody, "", OpNotContains, "Fatal error"}, true},
		{Condition{FromBody, "", OpNotContains, "Shop"}, false},
	} {
		if got := judge(t, header, strings.NewReader("<h1>Shop</h1>"), tc.condition); got.OK != tc.met {
			t.Errorf("%+v: %+v", tc.condition, got)
		}
	}
}

func TestS23_CHK_1_Order(t *testing.T) {
	t.Parallel()
	conditions := []Condition{
		{FromHeader, "X-Ready", OpExists, ""}, {FromJSON, "status", OpEquals, "ok"}, {FromBody, "", OpNotContains, "error"},
	}
	for _, tc := range []struct {
		name, body, keyword, want string
		code                      int
		ready                     bool
	}{
		{"all hold", `{"status":"ok"}`, "status", "", 200, true},
		{"status code first", `{}`, "absent", "status 500", 500, false},
		{"then the keyword", `{}`, "absent", "keyword missing", 200, false},
		{"then in their order", `{"status":"error"}`, "", "condition 1 not met: header X-Ready exists", 200, false},
		{"the second", `{"status":"error"}`, "", "condition 2 not met: json status equals", 200, true},
		{"the third", `{"status":"ok","x":"error"}`, "", "condition 3 not met: body not_contains", 200, true},
	} {
		r := request(t)
		r.Conditions, r.Keyword = conditions, tc.keyword
		got := NewHTTP(clock.NewFake(time.Unix(0, 0)), testClient(func(*http.Request) (*http.Response, error) {
			response := reply(tc.code, strings.NewReader(tc.body))
			if tc.ready {
				response.Header.Set("X-Ready", "1")
			}
			return response, nil
		})).Check(t.Context(), r)
		if got.Error != tc.want {
			t.Errorf("%s: %+v, want %q", tc.name, got, tc.want)
		}
	}
}

func TestS23_CHK_2_BodyLimit(t *testing.T) {
	t.Parallel()
	field := Condition{FromJSON, "a", OpExists, ""}
	found, absent := Condition{FromBody, "", OpContains, "needle"}, Condition{FromBody, "", OpNotContains, "needle"}
	pad := func(n int) string { return strings.Repeat(" ", n) }
	for _, tc := range []struct {
		name, body, want string
		condition        Condition
	}{
		{"JSON of the full size", `{"a":1}` + pad(maxBody-7), "", field},
		{"JSON over it", `{"a":1}` + pad(maxBody-6), bodyTooLarge, field},
		{"many small parts", "[" + strings.Repeat(`{"":0},`, 149_000) + `{"a":1}]`, "", Condition{FromJSON, "[149000].a", OpEquals, "1"}},
		{"deep nesting", strings.Repeat("[", 500_000), notJSON, field},
		{"not JSON", "<html>", notJSON, field},
		{"two answers", `{"a":1}{"a":2}`, notJSON, field},
		{"empty", "", notJSON, field},
		{"text at the edge", pad(maxBody-6) + "needle", "", found},
		{"text past the limit", pad(maxBody) + "needle", bodyTooLarge, found},
		{"no unwanted text in what was read", pad(maxBody + 1), bodyTooLarge, absent},
		{"unwanted text early in a long answer", "needle" + pad(maxBody), "condition 1 not met: body not_contains", absent},
		{"no unwanted text at all", "", "", absent},
	} {
		if got := judge(t, nil, strings.NewReader(tc.body), tc.condition); got.Error != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got.Error, tc.want)
		}
	}
	endless := readFunc(func(p []byte) (int, error) { return len(p), nil })
	if got := judge(t, nil, endless, field); got.Error != bodyTooLarge {
		t.Errorf("an endless answer: %+v", got)
	}
	broken := readFunc(func([]byte) (int, error) { return 0, errors.New("fixture") })
	if got := judge(t, nil, broken, field); got.Error != "http: body read failed" {
		t.Errorf("a broken answer: %+v", got)
	}
	if got := judge(t, nil, broken, Condition{FromHeader, "X-A", OpNotExists, ""}); !got.OK {
		t.Errorf("a header condition read the body: %+v", got)
	}
}

func TestS23_SEC_1_ReasonHoldsNoValue(t *testing.T) {
	t.Parallel()
	const secret = "canary-condition-fixture"
	header := http.Header{"X-Token": {secret}}
	for _, c := range []Condition{
		{FromJSON, "token", OpNotEquals, secret},
		{FromJSON, "token", OpEquals, "expected-fixture"},
		{FromJSON, "token", OpNotExists, ""},
		{FromJSON, "token", OpGreater, "1"},
		{FromHeader, "X-Token", OpEquals, "expected-fixture"},
		{FromHeader, "X-Token", OpNotExists, ""},
		{FromBody, "", OpNotContains, secret},
		{FromBody, "", OpContains, "expected-fixture"},
	} {
		got := judge(t, header, strings.NewReader(`{"token":"`+secret+`"}`), c)
		if got.OK || strings.Contains(got.Error, "fixture") || !strings.HasPrefix(got.Error, "condition 1 not met: ") {
			t.Errorf("%+v: %+v", c, got)
		}
	}
}

func TestS23_CHK_1_TimeoutEndsTheConditions(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancel()
	met := []Condition{{Source: FromBody, Op: OpContains, Value: "a"}}
	if got := checkConditions(ctx, met, nil, []byte("a")); got != "timeout" {
		t.Errorf("a met condition after the timeout: %q", got)
	}
}

func TestS23_CHK_6_LargeArraysAreCheap(t *testing.T) {
	doc := []byte(`{"n":[` + strings.Repeat("1,", 1<<19-16) + `2.50]}`)
	// search returns the best of three times that ten conditions take.
	search := func(value, want string) time.Duration {
		conditions := make([]Condition, 10)
		for i := range conditions {
			conditions[i] = Condition{Source: FromJSON, Name: "n", Op: OpContains, Value: value}
		}
		best := time.Hour
		for range 3 {
			start := time.Now()
			if got := checkConditions(t.Context(), conditions, nil, doc); !strings.HasPrefix(got, want) || (got == "") != (want == "") {
				t.Fatalf("contains %s: %q", value, got)
			}
			best = min(best, time.Since(start))
		}
		return best
	}
	// The first condition that fails ends the check, so the pass over the array without numbers is a tenth.
	pass, numbers := 10*search("x", "condition 1"), search("2.5", "")
	if numbers > 5*pass {
		t.Errorf("ten numbers took %v, ten plain passes %v", numbers, pass)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if hasElement(ctx, []byte("["+strings.Repeat("1,", 9000)+"7]"), "7") {
		t.Error("the search goes on after the end of the check")
	}
}

func TestS23_CHK_4_ElementsCompareAsFields(t *testing.T) {
	for _, tc := range []struct {
		array, want string
		found       bool
	}{
		{`["a\u0062","x"]`, "ab", true},
		{`["x"]`, `"x"`, false},
		{`[1.0]`, "1", true},
		{`["1"]`, "1", true},
		{`["1.0"]`, "1", false},
		{`[9007199254740992]`, "9007199254740993", false},
		{`[true,null]`, "null", true},
		{`[[1],{"a":1}]`, "1", false},
		{`[1e999]`, "2e999", false},
	} {
		if got := hasElement(t.Context(), []byte(tc.array), tc.want); got != tc.found {
			t.Errorf("%s contains %s: %v", tc.array, tc.want, got)
		}
	}
}
