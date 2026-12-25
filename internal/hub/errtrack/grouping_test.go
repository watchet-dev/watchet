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

func phpError(typ, value string, frames ...Frame) Event {
	return Event{Platform: "php", Exceptions: []Exception{{Type: typ, Value: value, Frames: frames}}}
}

func browserError(value string, frames ...Frame) Event {
	for i := range frames {
		frames[i].InApp = true
	}
	return Event{Platform: "javascript", Exceptions: []Exception{{Type: "TypeError", Value: value, Frames: frames}}}
}

type groupingCase struct {
	name string
	a, b Event
	same bool
}

func checkGrouping(t *testing.T, cases []groupingCase) {
	t.Helper()
	for _, tc := range cases {
		if got := fingerprint(tc.a) == fingerprint(tc.b); got != tc.same {
			t.Errorf("%s: one issue = %t, want %t", tc.name, got, tc.same)
		}
	}
}

func TestS4_GRP_5_FrameworkErrors(t *testing.T) {
	t.Parallel()
	index := Frame{Filename: "/public/index.php", InApp: true}
	artisan := Frame{Filename: "/artisan", InApp: true}
	vendor := Frame{Filename: "/vendor/laravel/framework/src/Illuminate/Container/Container.php", Function: `Illuminate\Container\Container::build`}
	other := Frame{Filename: "/vendor/laravel/framework/src/Illuminate/View/FileViewFinder.php", Function: `Illuminate\View\FileViewFinder::findInPaths`}
	app := Frame{Filename: "/app/Http/Controllers/OrderController.php", Function: `App\Http\Controllers\OrderController::show`, InApp: true}
	web := func(value string) Event { return phpError("E", value, index, vendor) }
	const down = "SQLSTATE[HY000] [2002] Connection refused (Connection: mysql, SQL: select * from `sessions` where `id` = %s limit 1)"
	const cache = "file_put_contents(/var/www/shop/storage/framework/cache/data/%s): Failed to open stream: No such file or directory"
	const session = "Session UQbk3TzP0aVd8LmXw2RfJ7ycN5sHgE4oKi1tBq%sM is gone"
	checkGrouping(t, []groupingCase{
		{"another message", web("Target class [OrderController] does not exist."), web("Target class [PaymentController] does not exist."), false},
		{"another vendor frame", web("same"), phpError("E", "same", index, other), false},
		{"jobs, artisan in-app", phpError("E", `App\Jobs\SendInvoice has been attempted too many times.`, artisan, vendor), phpError("E", `App\Jobs\SyncStock has been attempted too many times.`, artisan, vendor), false},
		{"jobs, no frame in-app", phpError("E", `App\Jobs\SendInvoice has been attempted too many times.`, vendor), phpError("E", `App\Jobs\SyncStock has been attempted too many times.`, vendor), false},
		{"numbers and ids", web("Order 17 of 123e4567-e89b-12d3-a456-426614174000 is gone"), web("Order 9 of 223e4567-e89b-12d3-a456-426614174999 is gone"), true},
		{"query values", web(fmt.Sprintf(down, "UQbk3TzPaVdLmXwRfJycNsHgEoKitBqMvArYdSn")), web(fmt.Sprintf(down, "pLw0")), true},
		{"file names", web(fmt.Sprintf(cache, "2f/3c/2f3c01")), web(fmt.Sprintf(cache, "a1/9b/a19bff")), true},
		{"random keys", web(fmt.Sprintf(session, "a")), web(fmt.Sprintf(session, "b")), true},
		{"duplicate value", web("SQLSTATE[23000]: 1062 Duplicate entry 'ann' for key 'users.name'"), web("SQLSTATE[23000]: 1062 Duplicate entry 'bob' for key 'users.name'"), true},
		{"second line", web("ERROR: duplicate key\nDETAIL: Key (name)=(ann)"), web("ERROR: duplicate key\nDETAIL: Key (name)=(bob)"), true},
		{"another host", web("cURL error 28 for https://a.example.com/v1/7"), web("cURL error 28 for https://b.example.com/v1/7"), false},
		{"another page of a host", web("cURL error 28 for https://a.example.com/v1/ann"), web("cURL error 28 for https://a.example.com/v1/bob"), true},
		// A frame of the app itself names the place, so the message stays out.
		{"app frame", phpError("E", "one", index, app, vendor), phpError("E", "two", index, app, vendor), true},
		{"thrown in the script itself", phpError("E", "one", vendor, index), phpError("E", "two", vendor, index), true},
	})
	if fingerprint(web("same")) != expectedHash("E",
		`/vendor/laravel/framework/src/Illuminate/Container/Container.php:Illuminate\Container\Container::build`, "/public/index.php:", "same") {
		t.Error("components of a framework error are not its frames and message")
	}
}

func TestS4_GRP_6_BundleNames(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"assets/app-B-x3k9Qa.js":                 "assets/app.js",
		"assets/client-kS-QRbY8.js":              "assets/client.js",
		"assets/entry-preview-C9Sy-MzB.js":       "assets/entry-preview.js",
		"assets/entry-preview-DhfypF-A.js":       "assets/entry-preview.js",
		"static/js/main.8f3a2b1c.chunk.js":       "static/js/main.chunk.js",
		"app.3f9a1c.min.js":                      "app.min.js",
		"vendor-DiwrgTda.bundle.js":              "vendor.bundle.js",
		"main-QLTKTTBU.js":                       "main.js",
		"S0rvKe2V.js":                            "<hash>.js",
		"js/3f9a1c22.js":                         "js/<hash>.js",
		"assets/B-x3k9Qa.js":                     "assets/<hash>.js",
		"/_app/immutable/chunks/DiwrgTda.js":     "/_app/immutable/chunks/<hash>.js",
		"/_app/immutable/nodes/12.S0rvKe2V.js":   "/_app/immutable/nodes/12.js",
		"/_nuxt/DiwrgTda.js":                     "/_nuxt/<hash>.js",
		"storage/framework/views/3f9a1c22d4.php": "storage/framework/views/3f9a1c22d4.php",
	} {
		if got := frameModule(in); got != want {
			t.Errorf("module %q = %q, want %q", in, got, want)
		}
	}
	for _, name := range []string{
		"index.js", "main.js", "app.min.js", "jquery.min.js", "jquery-3.7.1.min.js", "bootstrap.bundle.min.js",
		"runtime.chunk.js", "swiper-bundle.min.js", "date-fns-tz.js", "chart-area-v2.js", "app-user-v12.js",
		"foo-bar-baz1.js", "plugin-i18n-vue.js", "User-Card-Row.js", "my-iOS-View.js", "Login-Option-A.js",
		"view-3D-Chart.js", "page-Settings.js", "user-facade.js", "AppShell.js", "Settings.js", "facade.js",
		"i18nText.js", "s3Upload.js", "e2eTests.js", "HTMLView.js", "my_app_2.js", "main2024.js", "feed2024.js",
		"20240101.js", "checkout.js", "vue3-sfc.mjs", "UserController.php", "Handler.php",
	} {
		if got := frameModule("src/" + name); got != "src/"+name {
			t.Errorf("ordinary name %q became %q", name, got)
		}
	}
	chunk := func(name, function, value string) Event {
		return browserError(value, Frame{Filename: "https://shop.example.com/js/" + name, Function: function})
	}
	checkGrouping(t, []groupingCase{
		{"another build", chunk("S0rvKe2V.js", "submitOrder", "one"), chunk("B-x3k9Qa.js", "submitOrder", "one"), true},
		{"another error of a chunk without a name", chunk("S0rvKe2V.js", "submitOrder", "one"), chunk("S0rvKe2V.js", "submitOrder", "two"), false},
	})
}

func TestS4_GRP_7_MinifiedFunctions(t *testing.T) {
	t.Parallel()
	at := func(platform, function, value string) Event {
		e := browserError(value, Frame{Filename: "https://shop.example.com/app.js", Function: function})
		e.Platform = platform
		return e
	}
	js := func(function, value string) Event { return at("javascript", function, value) }
	checkGrouping(t, []groupingCase{
		{"renamed by a build", js("e", "t.map is not a function"), js("Xt", "n.map is not a function"), true},
		{"renamed owner", js("t.value", "one"), js("$n.value", "one"), true},
		{"renamed constructor", js("new t", "one"), js("new e", "one"), true},
		{"another error", js("e", "t.map is not a function"), js("e", "t.filter is not a function"), false},
		{"another readable function", js("showCart", "one"), js("showMenu", "one"), false},
		{"message of a readable function", js("showCart", "one"), js("showCart", "two"), true},
		{"other platforms keep short names", at("node", "go", "one"), at("node", "do", "one"), false},
	})
}

func TestS4_GRP_8_InlineScripts(t *testing.T) {
	t.Parallel()
	page := func(address, function, value string) Event {
		return browserError(value, Frame{Filename: address, Function: function})
	}
	const orders = "https://shop.example.com/orders/"
	checkGrouping(t, []groupingCase{
		{"another page", page(orders+"123", "?", "x is null"), page(orders+"ann?tab=1", "?", "x is null"), true},
		{"the front page", page(orders+"123", "buy", "x is null"), page("https://shop.example.com/", "buy", "x is null"), true},
		{"a page with an extension", page(orders+"123", "buy", "x is null"), page("https://shop.example.com/cart.php", "buy", "x is null"), true},
		{"page address in the message", page(orders+"ann", "buy", "failed at "+orders+"ann"), page(orders+"bob", "buy", "failed at "+orders+"bob"), true},
		{"another error", page(orders+"123", "?", "x is null"), page(orders+"123", "?", "cart is null"), false},
		{"another function", page(orders+"123", "buy", "x is null"), page(orders+"123", "sell", "x is null"), false},
		{"script files", page("https://shop.example.com/a.js", "run", "one"), page("https://shop.example.com/b.mjs?v=1", "run", "one"), false},
	})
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
