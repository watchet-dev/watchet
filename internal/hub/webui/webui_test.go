package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func fixture(script string) fstest.MapFS {
	return fstest.MapFS{
		"index.html":                {Data: []byte("<script data-label='a > b'>" + script + "</script><script SRC='/external.js'></script><!-- <script>ignored</script> -->")},
		"_app/immutable/main.js":    {Data: []byte("original")},
		"_app/immutable/main.js.br": {Data: []byte("brotli")},
		"_app/immutable/main.js.gz": {Data: []byte("gzip")},
		"logo.svg":                  {Data: []byte("<svg/>")},
	}
}

func call(t *testing.T, tree fstest.MapFS, method, target string, headers http.Header) *httptest.ResponseRecorder {
	t.Helper()
	handler, err := New(tree)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, target, nil)
	req.Header = headers
	w := httptest.NewRecorder()
	handler.Serve(w, req, true)
	return w
}

func TestS0_WEB_1_S0_WEB_2_Shell(t *testing.T) {
	t.Parallel()
	placeholder := call(t, nil, "GET", "/", nil)
	if placeholder.Code != 200 || !strings.Contains(placeholder.Body.String(), "make web") {
		t.Fatalf("placeholder: %d %s", placeholder.Code, placeholder.Body)
	}
	tree := fixture("start()")
	for _, tt := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/", string(tree["index.html"].Data), 200},
		{"GET", "/w/example/settings/", string(tree["index.html"].Data), 200},
		{"GET", "/_app/immutable", string(tree["index.html"].Data), 200},
		{"HEAD", "/logo.svg", "", 200},
		{"GET", "/logo.svg", "<svg/>", 200},
		{"GET", "/missing.wasm", "", 404},
		{"GET", "/api/unknown", "", 404},
		{"GET", "/dl/unknown", "", 404},
		{"POST", "/", "", 405},
	} {
		w := call(t, tree, tt.method, tt.path, nil)
		if w.Code != tt.status || (w.Code == 200 && w.Body.String() != tt.body) {
			t.Errorf("%s %s: %d %q", tt.method, tt.path, w.Code, w.Body)
		}
		if tt.method == "HEAD" && w.Header().Get("Content-Length") != "6" {
			t.Errorf("HEAD length: %v", w.Header())
		}
	}
	index := call(t, tree, "GET", "/", nil)
	for _, key := range []string{"Cache-Control", "Content-Type", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy", "Strict-Transport-Security"} {
		if placeholder.Header().Get(key) != index.Header().Get(key) {
			t.Errorf("%s differs between placeholder and index", key)
		}
	}
}

func TestS0_WEB_3_S0_WEB_4_CachingAndEncoding(t *testing.T) {
	t.Parallel()
	const asset = "/_app/immutable/main.js"
	for _, tt := range []struct{ accept, encoding, body string }{
		{"br;q=0.2, gzip", "br", "brotli"},
		{"br;q=0, gzip;q=0.7", "gzip", "gzip"},
		{"br;q=0, *;q=0.5", "gzip", "gzip"},
		{"br;q=0, gzip;q=0", "", "original"},
		{"", "", "original"},
	} {
		headers := http.Header{"Accept-Encoding": {tt.accept}}
		w := call(t, fixture("start()"), "GET", asset, headers)
		tag := fmt.Sprintf("\"%x\"", sha256.Sum256([]byte(tt.body)))
		tag = tag[:17] + "\""
		h := w.Header()
		if w.Code != 200 || w.Body.String() != tt.body || h.Get("Content-Encoding") != tt.encoding ||
			h.Get("Vary") != "Accept-Encoding" || !strings.Contains(h.Get("Content-Type"), "javascript") ||
			h.Get("ETag") != tag || h.Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("%q: %d %q %v", tt.accept, w.Code, w.Body, h)
		}
		ranged := http.Header{"Accept-Encoding": {tt.accept}, "Range": {"bytes=0-0"}}
		part := call(t, fixture("start()"), "GET", asset, ranged)
		if tt.encoding != "" && (part.Code != 200 || part.Body.String() != tt.body ||
			part.Header().Get("Content-Length") != strconv.Itoa(len(tt.body))) {
			t.Errorf("range %q: %d %q %v", tt.accept, part.Code, part.Body, part.Header())
		}
		headers.Set("If-None-Match", tag)
		cached := call(t, fixture("start()"), "GET", asset, headers)
		if cached.Code != 304 || cached.Body.Len() != 0 || cached.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("conditional %q: %d %q %v", tt.accept, cached.Code, cached.Body, cached.Header())
		}
	}
	if got := call(t, fixture("start()"), "GET", "/", nil).Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("index cache: %q", got)
	}
}

func TestS0_WEB_5_S0_WEB_6_CSP(t *testing.T) {
	t.Parallel()
	for _, script := range []string{"start()", "start(1)"} {
		h := call(t, fixture(script), "GET", "/", nil).Header()
		digest := sha256.Sum256([]byte(script))
		hash := base64.StdEncoding.EncodeToString(digest[:])
		want := "default-src 'self'; script-src 'self' 'sha256-" + hash + "'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'; object-src 'none'"
		if h.Get("Content-Security-Policy") != want || h.Get("X-Frame-Options") != "DENY" ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "same-origin" ||
			h.Get("Strict-Transport-Security") != "max-age=31536000" {
			t.Errorf("security headers: %v", h)
		}
	}
}

func TestS0_WEB_7_Traversal(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"/..%2flogo.svg", "/%2e%2e/logo.svg", "/folder%5c..%5clogo.svg", "/logo.svg%00", "/folder/%2e%2e/logo.svg"} {
		if w := call(t, fixture(""), "GET", target, nil); w.Code != 404 {
			t.Errorf("%s: %d", target, w.Code)
		}
	}
}

type checkedFS struct {
	fstest.MapFS
	t *testing.T
}

func (f checkedFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
		f.t.Fatalf("invalid embedded path: %q", name)
	}
	return f.MapFS.Open(name)
}

func FuzzSPAPath(f *testing.F) {
	for _, seed := range []string{"/", "/..%2f", "/%2e%2e/logo.svg", "/a%5c", "/a%00", "/_app/immutable/main.js"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, target string) {
		u, err := url.ParseRequestURI(target)
		if err != nil {
			return
		}
		handler, err := New(checkedFS{fixture(""), t})
		if err != nil {
			t.Fatal(err)
		}
		handler.Serve(httptest.NewRecorder(), &http.Request{Method: "GET", URL: u}, false)
	})
}
