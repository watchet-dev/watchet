package redact

import (
	"bytes"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"testing"
)

const fakeToken = "wts_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestS0_RED_1_MessagesErrorsAndGroups(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	handler := NewHandler(slog.NewJSONHandler(&output, nil))
	log := slog.New(handler).With(slog.Group("context", "comment", fakeToken)).WithGroup("request")
	log.ErrorContext(t.Context(), "message "+fakeToken,
		slog.Any("error", errors.New("request failed "+fakeToken)),
		slog.Group("nested", "value", fakeToken),
		slog.Any("map", map[string]string{"value": fakeToken}))
	if got := output.String(); strings.Contains(got, fakeToken) || strings.Count(got, "wts_***") != 5 {
		t.Fatalf("incorrect token redaction: %s", got)
	}
}

func TestS0_RED_2_SensitiveKeysAndAllowance(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	log := slog.New(NewHandler(slog.NewTextHandler(&output, nil)))
	keys := []string{"password", "passwd", "secret", "token", "authorization", "cookie", "setup_code", "api_key", "private_key", "encryption_key"}
	attrs := []slog.Attr{slog.Any("setup_code", Allow("authorized-value")), slog.Bool("stoken_set", true)}
	for _, key := range keys {
		attrs = append(attrs, slog.String("prefix_"+strings.ToUpper(key), "blocked-value"))
	}
	log.LogAttrs(t.Context(), slog.LevelInfo, "update", attrs...)
	if got := output.String(); strings.Contains(got, "blocked-value") || strings.Count(got, "***") != len(keys) ||
		!strings.Contains(got, "setup_code=authorized-value") || !strings.Contains(got, "stoken_set=true") {
		t.Fatalf("incorrect key redaction: %s", got)
	}
}

func TestS0_RED_3_RegisteredSubstring(t *testing.T) {
	t.Parallel()
	const value = "fixture-secret-12345"
	var output bytes.Buffer
	log := slog.New(NewHandler(slog.NewJSONHandler(&output, nil))).With("message", "prefix"+value+"suffix")
	Secret(value, "short")
	log.InfoContext(t.Context(), "short:"+value, "err", errors.New(value))
	if got := output.String(); strings.Contains(got, value) || !strings.Contains(got, "short:***") ||
		!strings.Contains(got, "prefix***suffix") || !strings.Contains(got, `"err":"***"`) {
		t.Fatalf("incorrect registered redaction: %s", got)
	}
}

func TestS0_RED_4_URL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ raw, want string }{
		{"https://u:p@example.test:443/a%2Fb?secret=1#fragment", "https://example.test:443/a%2Fb?***"},
		{"http://example.test/a?", "http://example.test/a"},
		{"/a?x", "/a?***"},
		{"https://example.test/#x", "https://example.test/"},
	} {
		parsed, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := URL(parsed); got != tc.want || parsed.String() != tc.raw {
			t.Errorf("URL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func FuzzRedact(f *testing.F) {
	f.Add("prefix " + fakeToken + " suffix")
	f.Add("")
	f.Fuzz(func(t *testing.T, input string) {
		out := String(input)
		if count := len(tokenPattern.FindAllString(out, -1)); count > 0 {
			t.Fatalf("found %d unmasked tokens", count)
		}
		if String(out) != out {
			t.Fatal("redaction changed on a second pass")
		}
	})
}

func TestS0_RED_2_NestedStructuredValues(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	log := slog.New(NewHandler(slog.NewJSONHandler(&output, nil)))
	u, err := url.Parse("https://user:blocked@example.test/?blocked#blocked")
	if err != nil {
		t.Fatal(err)
	}
	log.DebugContext(t.Context(), "disabled")
	log.InfoContext(t.Context(), "fields",
		"mixed", []any{true, 42, map[string]string{"private_key": "blocked"}},
		"url", u,
		"copy", *u,
		"blob", []byte(fakeToken),
		"unsupported", func() {})
	log.WithGroup("secret").InfoContext(t.Context(), "group", "comment", "blocked")
	got := output.String()
	for _, expected := range []string{`[true,42,{"private_key":"***"}]`, `"url":"https://example.test/?***"`, `"secret":"***"`, `"unsupported":"***"`, `"blob":"wts_***"`} {
		if !strings.Contains(got, expected) {
			t.Errorf("output missing %s", expected)
		}
	}
	if strings.Contains(got, "blocked") || strings.Contains(got, "disabled") {
		t.Fatal("output includes a masked or disabled value")
	}
}

func TestS1_DB_11_JSONKeepsNumbersAndSize(t *testing.T) {
	t.Parallel()
	Secret("98765432109876")
	escaped := `wta_` + fakeToken[4:]
	raw := `{"n":98765432109876543210,"html":"<a&b>","t":"` + escaped + `","nested":[{"k":null}]}`
	got, err := JSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"html":"<a&b>","n":98765432109876543210,"nested":[{"k":null}],"t":"wta_***"}`
	if string(got) != want {
		t.Fatalf("JSON() = %s, want %s", got, want)
	}
}
