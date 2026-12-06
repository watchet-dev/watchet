package errtrack

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestS4_GRP_1_ComponentOrder(t *testing.T) {
	t.Parallel()
	defaults := []string{"Inner", "value <n>", "Outer", "app.js:crash", "boot.js:start"}
	e := Event{Exceptions: []Exception{
		{Type: "Inner", Value: "value 93"},
		{Type: "Outer", Frames: []Frame{
			{Filename: "ignored.js", Function: "library"},
			{Filename: "boot.js", Function: "start", InApp: true},
			{Filename: "app.js", Function: "crash", InApp: true},
		}},
	}}
	for _, tc := range []struct{ custom, want []string }{
		{nil, defaults},
		{[]string{"part", "{{DeFaUlt}}", "after"}, append(append([]string{"part"}, defaults...), "after")},
		{[]string{"part", "after"}, []string{"part", "after"}},
	} {
		e.Fingerprint = tc.custom
		if got := fingerprint(e); got != expectedHash(tc.want...) {
			t.Errorf("components out of order for %v", tc.custom)
		}
	}
	e = Event{Exceptions: []Exception{{Frames: []Frame{{Filename: "a.js", Function: "call"}}}}}
	if fingerprint(e) != expectedHash("Error", "a.js:call") {
		t.Error("non-in-app frame fallback failed")
	}
	e = Event{Message: "rendered 100", messageTemplate: "template 432"}
	if fingerprint(e) != expectedHash("template <n>") {
		t.Error("message template was ignored")
	}
	if fingerprint(Event{Culprit: "job"}) != expectedHash("watchet:fallback:job") ||
		fingerprint(Event{}) != expectedHash("watchet:fallback:unknown") {
		t.Error("missing fallback components")
	}
}

func expectedHash(parts ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00"))))
}

func TestS4_GRP_2_NormalizeFrames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{"https://cdn.x/main.3f9a1c.js?one=x#y", "/main.js"},
		{"webpack://name/src/index-DiwrgTda.js", "/src/index.js"},
		{"app:///src/app-settings.js", "/src/app-settings.js"},
		{"/var/www/app/releases/42/public/index.php", "public/index.php"},
		{"/srv/code/releases/20260101/src/index.js", "src/index.js"},
		{"/home/fixture/project/index.php", "project/index.php"},
		{"/app/node_modules/.pnpm/react@18.3.1/index.js", "node_modules/.pnpm/react/index.js"},
		{`C:\code\pkg\main-1A2b3Cd_.js`, "C:/code/pkg/main.js"},
		{"releases/r/src/app.Ab234XYZ.js", "src/app.js"},
		{"app-release9.js", "app.js"},
		{"app-abcdEfg.js", "app-abcdEfg.js"},
		{"app-abcdEFGH.css", "app.css"},
		{"app-settings.js", "app-settings.js"},
	} {
		if got := frameModule(tc.in); got != tc.want {
			t.Errorf("module %q = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct{ in, want string }{
		{"{closure:/app/index.php:4}", "{closure}"},
		{"{closure:{closure:/app/index.php:15}:16}", "{closure}"},
		{"Object.<anonymous>", "<anonymous>"},
		{"some.Function.func9.1.2", "some.Function"},
		{"some.Function.func9.more", "some.Function.func9.more"},
	} {
		if got := frameFunction(tc.in); got != tc.want {
			t.Errorf("function %q = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestS4_GRP_3_NormalizeMessage(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{"id 123e4567-e89b-12d3-a456-426614174000", "id <uuid>"},
		{"id abcdef001234 and 234", "id <hex> and <n>"},
		{"mail test.user+hint@example.test", "mail <email>"},
		{"peer 192.0.2.32 and [2001:db8::1]", "peer <ip> and [<ip>]"},
		{"peer 2001:db8::1: [2001:db8::2], 2001:db8::3... or 2001:db8::", "peer <ip>: [<ip>], <ip>... or <ip>"},
		{"page https://example.test/about?e=12345678#response", "page https://example.test/about"},
		{"at 2026-12-06 and 2026-12-06T19:00:42Z", "at <ts> and <ts>"},
		{"value \"" + strings.Repeat("z", 33) + "\" short 'foo'", "value <str> short 'foo'"},
		{" Cut\t white\n space   now ", "Cut white space now"},
		{strings.Repeat("é", 300), strings.Repeat("é", 256)},
	} {
		if got := groupMessage(tc.in); got != tc.want {
			t.Errorf("grouped %q = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestS4_GRP_4_FingerprintsAndVariants(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/sentry/*/body.bin")
	if err != nil || len(files) != 8 {
		t.Fatalf("fixture set %d: %v", len(files), err)
	}
	for _, file := range files {
		dir := filepath.Dir(file)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			e := fixtureEvent(t, dir)
			expected, err := os.ReadFile(filepath.Join(dir, "fingerprint.txt"))
			if err != nil {
				t.Fatal(err)
			}
			got := fingerprint(e)
			if got != strings.TrimSpace(string(expected)) {
				t.Fatalf("fingerprint %s does not match golden", got)
			}
			if filepath.Base(dir) == "laravel-boom" {
				atDeployment := func(root string, line int) Event {
					variant := e
					variant.Exceptions = slices.Clone(e.Exceptions)
					for i := range variant.Exceptions {
						frames := slices.Clone(variant.Exceptions[i].Frames)
						variant.Exceptions[i].Frames = frames
						for j := range frames {
							f := &frames[j]
							f.Filename = root + "/" + strings.TrimPrefix(f.Filename, "/")
							f.AbsPath = root + "/" + strings.TrimPrefix(f.AbsPath, "/")
							if f.Module != "" {
								f.Module = root + "/" + strings.TrimPrefix(f.Module, "/")
							}
							f.LineNo += line
							f.Function = strings.ReplaceAll(f.Function, ":15}", fmt.Sprintf(":%d}", 15+line))
						}
					}
					return variant
				}
				first := atDeployment("/var/www/site/releases/abc", 0)
				second := atDeployment("/srv/other/releases/def", 90)
				if fingerprint(first) != fingerprint(second) {
					t.Fatal("deploy path and line changes split an issue")
				}
				e.Exceptions[0].Type = "DifferentException"
				if got == fingerprint(e) {
					t.Fatal("distinct exception type joined an issue")
				}
			}
			if filepath.Base(dir) == "browser-typeerror" {
				e.Exceptions[0].Frames = slices.Clone(e.Exceptions[0].Frames)
				for i := range e.Exceptions[0].Frames {
					f := &e.Exceptions[0].Frames[i]
					f.Filename = strings.ReplaceAll(f.Filename, "3f9a1c", "a0b1c2")
					f.AbsPath = strings.ReplaceAll(f.AbsPath, "3f9a1c", "a0b1c2")
					f.Module = strings.ReplaceAll(f.Module, "3f9a1c", "a0b1c2")
				}
				if got != fingerprint(e) {
					t.Fatal("bundle hash change split an issue")
				}
			}
		})
	}
}
