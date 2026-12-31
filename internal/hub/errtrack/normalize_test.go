package errtrack

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var fixtureReceived = time.Date(2026, 12, 6, 19, 15, 0, 0, time.UTC)

func testProjectPrivacy() projectRow {
	return projectRow{scrubEnabled: true, ipMode: "truncate"}
}

func TestS4_NRM_1_S4_NRM_2_S4_NRM_5_S4_NRM_6_Normalize(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("é", 550)
	frame := `{"filename":"` + text + `","function":"fn","in_app":true,"lineno":42}`
	exception := `{"type":"RuntimeException","value":"` + text + `","stacktrace":{"frames":[` + strings.TrimSuffix(strings.Repeat(frame+",", 60), ",") + `]}}`
	payload := `{"level":[],"platform":"cocoa","logger":"` + text + `","exception":{"values":[` +
		strings.Repeat(`{"type":"inner"},`, 5) + exception + `]},"tags":{"other":42,"obj":{"ok":true}},"logentry":{"formatted":"formatted","message":"template"},"user":{"username":"` + string([]byte{0xff}) + `"},"obsolete":true}`
	e := normalize([]byte(payload), "", fixtureReceived, false)
	if e.Level != "error" || e.Platform != "other" || e.Environment != "production" || len(e.Logger) != 200 ||
		len(e.Exceptions) != 5 || len(e.Exceptions[4].Frames) != 50 || len(e.Exceptions[4].Value) != 1024 ||
		len(e.Exceptions[4].Frames[0].Filename) != 500 || e.Message != "formatted" || e.messageTemplate != "template" ||
		len(e.Tags) != 2 || e.Tags[0] != [2]string{"other", "42"} || e.Tags[1] != [2]string{"obj", `{"ok":true}`} ||
		e.User.Username != "�" || !utf8.ValidString(e.Logger) {
		t.Fatal("normalized scalar, sequence or exception bounds were not applied")
	}
	legacy := normalize([]byte(`{"exception":{"type":"Legacy"},"message":{"message":"text"},"tags":[["a",1],["b","two"],[17,"bad"]]}`), "", fixtureReceived, false)
	if len(legacy.Exceptions) != 1 || legacy.Exceptions[0].Type != "Legacy" || legacy.Message != "text" ||
		len(legacy.Tags) != 2 || legacy.Tags[0] != [2]string{"a", "1"} {
		t.Fatal("legacy fields were not accepted")
	}
	bare := normalize([]byte(`{"exception":[{"type":"One"},{"type":"Two"}],"message":"string"}`), "", fixtureReceived, false)
	if len(bare.Exceptions) != 2 || bare.Exceptions[1].Type != "Two" || bare.Message != "string" {
		t.Fatal("bare exception sequence or string message not accepted")
	}
}

func TestS4_NRM_1_KeepsTheNearestSourceLines(t *testing.T) {
	t.Parallel()
	// The Node.js SDK sends seven lines on each side.
	e := normalize([]byte(`{"exception":[{"type":"E","stacktrace":{"frames":[{"lineno":100,"context_line":"l100",
		"pre_context":["l93","l94","l95","l96","l97","l98","l99"],
		"post_context":["l101","l102","l103","l104","l105","l106","l107"]}]}}]}`), "", fixtureReceived, false)
	frame := e.Exceptions[0].Frames[0]
	if got := strings.Join(frame.PreContext, " "); got != "l95 l96 l97 l98 l99" {
		t.Errorf("lines before = %s", got)
	}
	if got := strings.Join(frame.PostContext, " "); got != "l101 l102 l103 l104 l105" {
		t.Errorf("lines after = %s", got)
	}
}

func TestS4_NRM_2_WronglyTypedHandledIsAbsent(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	for _, tc := range []struct {
		raw  string
		want *bool
	}{
		{`true`, &yes},
		{`false`, &no},
		{`"true"`, nil},
		{`1`, nil},
		{`0`, nil},
		{`null`, nil},
		{`{}`, nil},
	} {
		e := normalize([]byte(`{"exception":{"values":[{"type":"E","mechanism":{"type":"generic","handled":`+tc.raw+`}}]}}`), "", fixtureReceived, false)
		got := e.Exceptions[0].Mechanism.Handled
		if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
			t.Errorf("handled %s -> %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestS4_NRM_1_S4_SCR_7_NumericUserID(t *testing.T) {
	t.Parallel()
	key := bytes.Repeat([]byte{42}, 32)
	for _, tc := range []struct{ raw, want string }{
		{`42`, "42"},
		{`"42"`, "42"},
		{`9007199254740993`, "9007199254740993"},
		{`-7`, "-7"},
		{`true`, ""},
		{`null`, ""},
		{`{"id":42}`, ""},
		{`[42]`, ""},
	} {
		e := normalize([]byte(`{"user":{"id":`+tc.raw+`}}`), "", fixtureReceived, false)
		if e.User.ID != tc.want {
			t.Errorf("user id %s -> %q, want %q", tc.raw, e.User.ID, tc.want)
		}
		if hash := eventUserHash(e.User, netip.Addr{}, key); (hash != nil) != (tc.want != "") {
			t.Errorf("user id %s hashed: %t", tc.raw, hash != nil)
		}
	}
}

func TestS4_NRM_3_S4_NRM_4_IdentityAndTime(t *testing.T) {
	t.Parallel()
	now := fixtureReceived
	for _, tc := range []struct{ raw, want string }{
		{"ABCDEF0123456789abcdef0123456789", "abcdef0123456789abcdef0123456789"},
		{"ABCDEF01-2345-6789-ABCD-EF0123456789", "abcdef0123456789abcdef0123456789"},
	} {
		e := normalize([]byte(fmt.Sprintf(`{"event_id":%q}`, tc.raw)), "", now, false)
		if e.ID != tc.want {
			t.Errorf("id=%s, want %s", e.ID, tc.want)
		}
	}
	for _, tc := range []struct {
		raw  string
		want int64
	}{
		{"null", now.UnixMilli()},
		{"true", now.UnixMilli()},
		{`"invalid"`, now.UnixMilli()},
		{fmt.Sprintf("%q", now.Add(-31*24*time.Hour).Format(time.RFC3339)), now.UnixMilli()},
		{fmt.Sprintf("%q", now.Add(61*time.Second).Format(time.RFC3339)), now.UnixMilli()},
		{fmt.Sprintf("%q", now.Add(-time.Hour).Format(time.RFC3339)), now.Add(-time.Hour).UnixMilli()},
		{fmt.Sprintf("%d.250", now.Unix()), now.UnixMilli() + 250},
	} {
		e := normalize([]byte(`{"event_id":"bad","timestamp":`+tc.raw+`}`), "", now, false)
		if e.TS != tc.want || e.Received != now.UnixMilli() || !validSentryKey(e.ID) {
			t.Errorf("timestamp %s -> %d (want %d), invalid identity or receipt", tc.raw, e.TS, tc.want)
		}
	}
}

func TestS4_NRM_7_S4_NRM_8_SizedStoredEvent(t *testing.T) {
	t.Parallel()
	largeFrame := Frame{
		Filename: strings.Repeat("f", 500), Function: strings.Repeat("g", 200),
		ContextLine: strings.Repeat("c", 200), PreContext: []string{strings.Repeat("p", 200)}, InApp: true,
	}
	event := Event{ID: testEventID, Platform: "php", Level: "error", Message: strings.Repeat("a", 8192), Transaction: "tx"}
	for range 5 {
		ex := Exception{Type: "Failure", Value: "first\nsecond"}
		for range 50 {
			ex.Frames = append(ex.Frames, largeFrame)
		}
		event.Exceptions = append(event.Exceptions, ex)
	}
	for range 30 {
		event.Breadcrumbs = append(event.Breadcrumbs, Breadcrumb{Message: strings.Repeat("b", 500)})
	}
	event.Extra = map[string]any{"note": strings.Repeat("e", 3500)}
	deriveLabels(&event)
	if event.Title != "Failure: first" || len(event.Culprit) != 200 {
		t.Fatal("title or culprit does not match scrubbed outermost exception")
	}
	packed, err := encodeEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	if len(packed) > 66560 {
		t.Fatal("compressed event exceeds the store cap")
	}
	reader, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil || len(data) > 64<<10 {
		t.Fatalf("stored event bytes=%d: %v", len(data), err)
	}
	var got Event
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Breadcrumbs) != 0 || len(got.Extra) != 0 || len(got.Exceptions[0].Frames) < 10 ||
		len(got.Exceptions[0].Frames) >= 50 || got.Exceptions[0].Frames[0].ContextLine != "" {
		t.Fatal("stored event did not trim the required fields or frame range")
	}
}

// expensiveEvent is far over the size limit whatever is removed first: escaping makes every "<" six bytes.
func expensiveEvent() Event {
	fill := func(n int) string { return strings.Repeat("<", n) }
	lines := []string{fill(200), fill(200), fill(200), fill(200), fill(200)}
	e := Event{ID: testEventID, Platform: "javascript", Level: "error"}
	for range 5 {
		ex := Exception{Type: "E", Value: "v"}
		for range 50 {
			ex.Frames = append(ex.Frames, Frame{
				Filename: fill(500), AbsPath: fill(500), Module: fill(200), Function: fill(200),
				ContextLine: fill(200), PreContext: lines, PostContext: lines,
			})
		}
		e.Exceptions = append(e.Exceptions, ex)
	}
	for range 30 {
		e.Breadcrumbs = append(e.Breadcrumbs, Breadcrumb{Message: "<"})
	}
	return e
}

// Not parallel: runtime.MemStats counts the allocations of the whole process.
func TestS4_NRM_8_TrimmingBoundedWork(t *testing.T) {
	e := expensiveEvent()
	full, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	data, err := storedJSON(e)
	runtime.ReadMemStats(&after)
	if err != nil || len(data) > maxStoredJSON {
		t.Fatalf("stored %d bytes: %v", len(data), err)
	}
	// Encoding the whole event again for every removed breadcrumb and frame takes about ninety times its size.
	if spent := after.TotalAlloc - before.TotalAlloc; spent > 25*uint64(len(full)) {
		t.Fatalf("trimming an event of %d encoded bytes allocated %d", len(full), spent)
	}
}

func TestS4_NRM_6_NestedDataIsNotDecodedWhenItCannotFit(t *testing.T) {
	// TotalAlloc is process-wide, so this test runs before parallel tests.
	nested := strings.Repeat(`{"":`, 900) + "1" + strings.Repeat("}", 900)
	raw := json.RawMessage(`{"kept":"yes","deep":[` + strings.Repeat(nested+",", 220) + `1],"after":1}`)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	values, _ := boundedObject(raw, 1024, 500)
	runtime.ReadMemStats(&after)
	if len(values) != 1 || values["kept"] != "yes" {
		t.Fatalf("kept %v", values)
	}
	if spent := after.TotalAlloc - before.TotalAlloc; spent > 10<<20 {
		t.Fatalf("%d bytes of nested data allocated %d", len(raw), spent)
	}
}

func TestS4_NRM_8_TrimmingRemovesNoMoreThanNeeded(t *testing.T) {
	t.Parallel()
	crumbs := Event{ID: testEventID, Message: strings.Repeat("m", 8<<10), Contexts: map[string]any{"trace_id": "t"}}
	for i := range 30 {
		crumbs.Breadcrumbs = append(crumbs.Breadcrumbs, Breadcrumb{
			Message: strings.Repeat("<", 400+i), Data: map[string]any{"n": strings.Repeat("d", 900)},
		})
	}
	frames := Event{ID: testEventID}
	for i := range 5 {
		ex := Exception{Type: "E"}
		for j := range 50 {
			ex.Frames = append(ex.Frames, Frame{Filename: strings.Repeat("f", 300+i+j), LineNo: j + 1})
		}
		frames.Exceptions = append(frames.Exceptions, ex)
	}
	for name, e := range map[string]Event{"breadcrumbs": crumbs, "frames": frames} {
		data, err := storedJSON(e)
		if err != nil {
			t.Fatal(err)
		}
		var got Event
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		// The largest breadcrumb and frame above take under 3700 and 400 bytes.
		spare, removed, limit := maxStoredJSON-len(data), len(e.Breadcrumbs)-len(got.Breadcrumbs), 3700
		if name == "frames" {
			removed, limit = 0, 400
			for i, ex := range got.Exceptions {
				removed += len(e.Exceptions[i].Frames) - len(ex.Frames)
				if ex.Frames[0].LineNo != 1 || ex.Frames[len(ex.Frames)-1].LineNo != 50 {
					t.Errorf("frames of exception %d were not removed from the middle", i)
				}
			}
		} else if got.Breadcrumbs[len(got.Breadcrumbs)-1].Message != e.Breadcrumbs[29].Message {
			t.Error("the newest breadcrumb was removed first")
		}
		if removed == 0 || spare < 0 || spare > limit {
			t.Errorf("%s: removed %d and left %d bytes of the limit unused", name, removed, spare)
		}
	}
}

func TestS4_NRM_8_MinimalStoredEvent(t *testing.T) {
	t.Parallel()
	escaped := strings.Repeat("\x01", 200)
	frame := Frame{Filename: strings.Repeat("\x01", 500), AbsPath: strings.Repeat("\x01", 500), Function: escaped, Module: escaped}
	e := Event{
		ID: testEventID, Platform: "php", Level: "error",
		Logger: escaped, Transaction: escaped, Release: escaped, Environment: escaped,
		ServerName: escaped, Dist: escaped, Message: strings.Repeat("\x01", 8<<10),
	}
	for range 5 {
		ex := Exception{Type: escaped, Value: escaped, Mechanism: &Mechanism{Type: escaped}}
		for range 50 {
			ex.Frames = append(ex.Frames, frame)
		}
		e.Exceptions = append(e.Exceptions, ex)
	}
	deriveLabels(&e)
	data, err := storedJSON(e)
	if err != nil || len(data) > maxStoredJSON {
		t.Fatalf("minimal event serialized to %d bytes: %v", len(data), err)
	}
	var result Event
	err = json.Unmarshal(data, &result)
	if err != nil || len(result.Exceptions) != 5 || len(result.Exceptions[0].Frames) != 0 {
		t.Fatalf("expected minimal event: %v", err)
	}
	t.Logf("minimal event serialized to %d bytes with maximum escaped fields", len(data))
}

func TestS4_SCR_1_S4_SCR_2_S4_SCR_3_S4_SCR_4_S4_SCR_5_S4_SCR_6_S4_SCR_7_Scrub(t *testing.T) {
	t.Parallel()
	const body = `{
		"message":"4111-1111-1111-1111 4111-1111-1111-1112 Bearer TOKEN https://host.test/path?x=one#frag",
		"user":{"id":"fixture","email":"synthetic@example.test","ip_address":"{{auto}}"},
		"request":{"url":"https://host.test/path?secret=x#frag","data":"never","query_string":"never","env":{"x":true},
			"headers":{"Cookie":"never","Authorization":"never","Set-Cookie":"never","User-Agent":"test","Referer":"https://host.test/ref?x=y"}},
		"exception":{"type":"Failure","value":"Bearer sample\nignored"},
		"tags":[["api-key","tag-canary"]],
		"breadcrumbs":{"values":[{"message":"crumb","data":{"private-key":"crumb-canary","nested":[{"password":"nested-canary"}]}}]},
		"extra":{"sub":{"session":"extra-canary"}}
	}`
	cfg := testProjectPrivacy()
	cfg.keepExtra = true
	e := normalize([]byte(body), "", fixtureReceived, cfg.keepExtra)
	ip := netip.MustParseAddr("192.0.2.114")
	key := bytes.Repeat([]byte{42}, 32)
	hash := eventUserHash(e.User, ip, key)
	if hash == nil || *hash != *eventUserHash(e.User, ip, key) || *hash == *eventUserHash(e.User, ip, bytes.Repeat([]byte{43}, 32)) {
		t.Fatal("user hash is unstable or shared across projects")
	}
	scrub(&e, cfg, ip)
	deriveLabels(&e)
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, canary := range []string{
		"4111-1111-1111-1111", "Bearer TOKEN", "x=one", "synthetic@example.test", "192.0.2.114",
		"\"never\"", "tag-canary", "crumb-canary", "nested-canary", "extra-canary", "Bearer sample",
	} {
		if bytes.Contains(data, []byte(canary)) {
			t.Errorf("scrubbed event retained %q", canary)
		}
	}
	if e.User.IP != "192.0.2.0" || len(e.Request.Headers) != 2 || e.Title != "Failure: Bearer [Filtered]" ||
		!strings.Contains(e.Message, "4111-1111-1111-1112") || e.Request.Headers["Referer"] != "https://host.test/ref" {
		t.Fatal("privacy rule removed a permitted field or did not redact the title")
	}
	for _, tc := range []struct{ mode, input, want string }{
		{"truncate", "2001:db8:abcd:1234::9", "2001:db8:abcd::"},
		{"full", "2001:db8:abcd:1234::9", "2001:db8:abcd:1234::9"},
		{"none", "192.0.2.200", ""},
		{"full", "invalid", ""},
		{"full", "{{auto}}", "192.0.2.114"},
	} {
		event := normalize([]byte(body), "", fixtureReceived, true)
		event.User.IP = tc.input
		cfg.ipMode, cfg.keepEmail, cfg.scrubEnabled, cfg.keepExtra = tc.mode, true, false, false
		scrub(&event, cfg, ip)
		if event.User.IP != tc.want || event.User.Email != "synthetic@example.test" || event.Request.URL != "https://host.test/path" ||
			len(event.Request.Headers) != 2 || event.Extra != nil || !strings.Contains(event.Message, "Bearer TOKEN") {
			t.Errorf("privacy config %s/%s did not apply", tc.mode, tc.input)
		}
	}
}

func TestS4_SCR_1_SensitiveKeysBeforeTruncation(t *testing.T) {
	t.Parallel()
	tagKey := strings.Repeat("x", 32) + "password"
	dataKey := strings.Repeat("y", shortString) + "password"
	payload := []byte(fmt.Sprintf(`{
		"tags":[[%q,"tag-canary"]],
		"breadcrumbs":[{"data":{%q:"breadcrumb-canary",%q:"short-canary"}}],
		"extra":{%q:"extra-canary",%q:"short-canary"}
	}`, tagKey, dataKey, tagKey, dataKey, tagKey))
	e := normalize(payload, "", fixtureReceived, true)
	for _, enabled := range []bool{false, true} {
		scrub(&e, projectRow{keepExtra: true, scrubEnabled: enabled}, netip.Addr{})
		tag, crumb, extra, short := "tag-canary", "breadcrumb-canary", "extra-canary", "short-canary"
		if enabled {
			tag, crumb, extra, short = filtered, filtered, filtered, filtered
		}
		if got := e.Tags[0]; got != [2]string{tagKey[:32], tag} {
			t.Errorf("tag with scrubbing %t = %q", enabled, got)
		}
		if got := e.Breadcrumbs[0].Data; got[dataKey[:shortString]] != crumb || got[tagKey] != short {
			t.Errorf("breadcrumb data with scrubbing %t = %v", enabled, got)
		}
		if got := e.Extra; got[dataKey[:shortString]] != extra || got[tagKey] != short {
			t.Errorf("extra with scrubbing %t = %v", enabled, got)
		}
	}
}

func TestS4_SCR_1_S4_SCR_2_SecretsInsideTexts(t *testing.T) {
	t.Parallel()
	const insert = `SQLSTATE[23000]: Integrity constraint violation: 1062 Duplicate entry '+79990001122' for key 'users.phone' ` +
		`(Connection: mysql, SQL: insert into ` + "`users` (`phone`, `password`)" + ` values (+79990001122, $2y$12$canary)`
	for _, tc := range []struct{ name, in, want string }{
		{"page of the same site", "/reset-password?token=canary&email=x#frag", "/reset-password"},
		{"page inside a text", `GET /reset/a?code=canary failed, see "/help#canary"`, `GET /reset/a failed, see "/help"`},
		{"question", "Is /tmp full? Yes / no? #1", "Is /tmp full? Yes / no? #1"},
		{"email", "No user 'jane.doe+x@mail.example.com' in app@1.2.3", "No user '<email>' in app@1.2.3"},
		{"pairs", "host=db;password=canary; api_key='two words' user=app", "host=db;password=[Filtered]; api_key=[Filtered] user=app"},
		{"JSON", `body {"password":"ca\"nary x","n":1,"token": 42}`, `body {"password":[Filtered],"n":1,"token": [Filtered]}`},
		{"escaped JSON", `{\"secret\":\"canary two\",\"n\":1}`, `{\"secret\":[Filtered],\"n\":1}`},
		{"cut JSON", `{"api_key":"canary two`, `{"api_key":[Filtered]`},
		{"PHP array", `['password' => 'canary']`, `['password' => [Filtered]]`},
		{"list", `{"n":1,"tokens":["canary","canary"]}`, `{"n":1,"tokens":[Filtered]`},
		{"object", `{"password":{"old":"canary","new":"canary"},"n":1}`, `{"password":[Filtered]`},
		{"escaped slashes", `{"a":"\/cb?code=canary","b":"https:\/\/x.test\/cb?code=canary"}`, `{"a":"\/cb","b":"https://x.test/cb"}`},
		{"image", "/img/logo@2x.png", "/img/logo@2x.png"},
		{"words", "Unexpected token: }, session: not found", "Unexpected token: }, session: not found"},
		{"Laravel insert", insert, `SQLSTATE[23000]: Integrity constraint violation: 1062 Duplicate entry '[Filtered]' for key 'users.phone' ` +
			`(Connection: mysql, SQL: insert into ` + "`users` (`phone`, `password`)" + ` values [Filtered]`},
		{"Laravel select", "x (SQL: select * from `t` where `name` = Jane Doe limit 1)", "x (SQL: select * from `t` where [Filtered]"},
		{"Laravel update", "x (SQL: update `t` set `name` = Jane)", "x (SQL: update `t` set [Filtered]"},
		{"SQLAlchemy", "boom\n[SQL: INSERT INTO t (a) VALUES (%(a)s)]\n[parameters: {'a': 'canary'}]", "boom\n[SQL: INSERT INTO t (a) VALUES [Filtered]"},
		{"PostgreSQL key", "DETAIL:  Key (lower(phone))=(+7 (999) 1) already exists.\nnext", "DETAIL:  Key (lower(phone))=([Filtered]) already exists.\nnext"},
		{"PostgreSQL row", "DETAIL:  Failing row contains (1, Jane, null).\nnext", "DETAIL:  Failing row contains ([Filtered]\nnext"},
	} {
		got := maskText(tc.in, false)
		if got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
		if again := maskText(got, false); again != got {
			t.Errorf("%s: a second pass changed it to %s", tc.name, again)
		}
	}
	if got := maskText("jane@mail.example.com", true); got != "jane@mail.example.com" {
		t.Errorf("a project that keeps emails stored %s", got)
	}

	const body = `{
		"transaction":"/reset?token=canary",
		"user":{"id":"canary@example.test","username":"canary@example.test"},
		"tags":{"page":"/reset?token=canary","http.query":"canary"},
		"exception":{"type":"QueryException","value":"x (SQL: update users set remember_token = canary)",
			"stacktrace":{"frames":[{"filename":"a.js","function":"f","context_line":"const re = /a?b/, token=read()"}]}},
		"breadcrumbs":[{"message":"to /reset?token=canary","data":{"to":"/reset?token=canary","url":"/api?key=canary","http.query":"canary","http.fragment":"canary"}}],
		"extra":{"next":{"url.query":"canary","query_string":"canary","from":"/reset?token=canary"}}
	}`
	cfg := testProjectPrivacy()
	cfg.keepExtra = true
	e := normalize([]byte(body), "", fixtureReceived, true)
	scrub(&e, cfg, netip.Addr{})
	deriveLabels(&e)
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("canary")) {
		t.Errorf("scrubbed event kept a value: %s", data)
	}
	if line := e.Exceptions[0].Frames[0].ContextLine; line != "const re = /a?b/, token=read()" {
		t.Errorf("a line of code became %s", line)
	}
	if e.Title != "QueryException: x (SQL: update users set [Filtered]" {
		t.Errorf("title = %s", e.Title)
	}
}

// Not parallel: testing.AllocsPerRun counts the allocations of the whole process.
func TestS4_NRM_1_RepeatedKeysBoundedWork(t *testing.T) {
	const keys, repeats = 400, 2000
	var payload strings.Builder
	payload.WriteString(`{"extra":{`)
	for i := range keys {
		fmt.Fprintf(&payload, `"k%03d":1,`, i)
	}
	payload.WriteString(strings.Repeat(`"k000":2,`, repeats))
	payload.WriteString(`"last":3}}`)
	var e Event
	allocs := testing.AllocsPerRun(1, func() { e = normalize([]byte(payload.String()), "", fixtureReceived, true) })
	if len(e.Extra) != keys+1 || e.Extra["k000"] != json.Number("2") || e.Extra["last"] != json.Number("3") ||
		objectSize(e.Extra) > 4<<10 {
		t.Fatalf("extra with repeated keys: %d keys, k000=%v, last=%v", len(e.Extra), e.Extra["k000"], e.Extra["last"])
	}
	// Re-encoding the whole object for every entry takes hundreds of allocations per repeated key.
	if allocs > 100*repeats {
		t.Fatalf("normalizing %d repeated keys took %.0f allocations", repeats, allocs)
	}
}

// Not parallel: testing.AllocsPerRun counts the allocations of the whole process.
func TestS4_SCR_1_GrownObjectsBoundedWork(t *testing.T) {
	const keys = 340
	var payload strings.Builder
	payload.WriteString(`{"extra":{"a":1`)
	for i := range keys {
		fmt.Fprintf(&payload, `,"card%03d":1`, i)
	}
	payload.WriteString(`}}`)
	// AllocsPerRun calls the function once before it counts, and scrubbing changes the event.
	var events []Event
	for range 2 {
		events = append(events, normalize([]byte(payload.String()), "", fixtureReceived, true))
	}
	e := events[1]
	if len(e.Extra) != keys+1 {
		t.Fatalf("extra kept %d keys before scrubbing, want %d", len(e.Extra), keys+1)
	}
	// Every value grows to "[Filtered]", so about half of the keys no longer fit.
	allocs := testing.AllocsPerRun(1, func() {
		scrub(&events[0], projectRow{keepExtra: true, scrubEnabled: true}, netip.Addr{})
		events = events[1:]
	})
	size := objectSize(e.Extra)
	if len(e.Extra) >= keys || e.Extra["a"] != json.Number("1") || size > 4<<10 || size < 4<<10-len(`,"card000":"[Filtered]"`) {
		t.Fatalf("scrubbed extra holds %d keys in %d bytes", len(e.Extra), size)
	}
	// Encoding the whole object again for every dropped key takes hundreds of allocations per key.
	if allocs > 50*keys {
		t.Fatalf("scrubbing %d keys took %.0f allocations", keys, allocs)
	}
}

func fixtureEvent(t *testing.T, dir string) Event {
	t.Helper()
	wire, err := os.ReadFile(filepath.Join(dir, "body.bin"))
	if err != nil {
		t.Fatal(err)
	}
	var body io.Reader = bytes.NewReader(wire)
	if len(wire) > 2 && wire[0] == 0x1f && wire[1] == 0x8b {
		gz, err := gzip.NewReader(body)
		if err != nil {
			t.Fatal(err)
		}
		defer gz.Close()
		body = gz
	}
	cfg := testProjectPrivacy()
	var event Event
	process := func(b []byte, fallbackID string) string {
		event = normalize(b, fallbackID, fixtureReceived, cfg.keepExtra)
		scrub(&event, cfg, netip.MustParseAddr("127.0.0.1"))
		deriveLabels(&event)
		return event.ID
	}
	if filepath.Base(dir) == "store-legacy" {
		_, err = parseStore(body, process)
	} else {
		_, err = parseEnvelope(body, func() bool { return true }, process)
	}
	if err != nil || event.ID == "" {
		t.Fatalf("fixture parsing failed: %v", err)
	}
	return event
}

func TestS4_NRM_1_S4_SCR_7_FixtureExpected(t *testing.T) {
	t.Parallel()
	paths, err := os.ReadDir("testdata/sentry")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if !path.IsDir() {
			continue
		}
		t.Run(path.Name(), func(t *testing.T) {
			dir := filepath.Join("testdata/sentry", path.Name())
			got, err := storedJSON(fixtureEvent(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			golden := filepath.Join(dir, "expected.json")
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, want); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, compact.Bytes()) {
				offset := len(got)
				for i := range min(len(got), compact.Len()) {
					if got[i] != compact.Bytes()[i] {
						offset = i
						break
					}
				}
				t.Fatalf("normalized event differs from golden fixture at byte %d (%d vs %d bytes)", offset, len(got), compact.Len())
			}
		})
	}
}
