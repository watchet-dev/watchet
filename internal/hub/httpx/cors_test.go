package httpx_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func TestS4_HTTP_1_RawBody(t *testing.T) {
	t.Parallel()
	router := httpx.NewRouter(httpx.RouterDeps{})
	handler := func(w http.ResponseWriter, r *http.Request) error {
		_, err := io.Copy(io.Discard, r.Body)
		if err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	router.Handle("POST /api/raw", access.Public, handler, httpx.RawBody(), httpx.BodyLimit(4))
	router.Handle("POST /api/json", access.Public, handler)
	for _, tc := range []struct {
		path, contentType, body string
		want                    int
	}{
		{"/api/raw", "text/plain", "test", 204},
		{"/api/raw", "", "test", 204},
		{"/api/raw", "application/x-sentry-envelope", "test!", 413},
		{"/api/json", "text/plain", "test", 415},
	} {
		r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %q returned %d, want %d", tc.path, tc.contentType, w.Code, tc.want)
		}
	}
}

func TestS4_HTTP_2_MachineCORS(t *testing.T) {
	t.Parallel()
	router := httpx.NewRouter(httpx.RouterDeps{AuthenticateMachine: func(r *http.Request, _ string) (*http.Request, func(), error) {
		if r.Method == http.MethodOptions {
			t.Error("preflight ran machine authorization")
		}
		if r.Header.Get("X-Test-Key") == "" {
			return r, nil, &httpx.Error{Status: 401, Code: "unauthenticated", Message: "key required"}
		}
		return r, nil, nil
	}})
	handler := func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		if r.Header.Get("X-Test-Rate-Limited") == "yes" {
			return &httpx.Error{Status: 429, Code: "rate_limited", Message: "too many requests", RetryAfter: time.Second}
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	router.Handle("POST /api/cors", access.Machine("sentry"), handler, httpx.CORS(), httpx.RawBody(), httpx.BodyLimit(4),
		httpx.PreBody(func(r *http.Request) error {
			if r.Method == http.MethodOptions {
				t.Error("preflight ran pre-body check")
			}
			return nil
		}))
	router.Handle("POST /api/session", access.Session, handler)
	for _, tc := range []struct {
		method, path, body string
		key, limited       bool
		want               int
	}{
		{http.MethodOptions, "/api/cors", "", false, false, 204},
		{http.MethodPost, "/api/cors", "", false, false, 401},
		{http.MethodPost, "/api/cors", "12345", false, false, 413},
		{http.MethodPost, "/api/cors", "", true, true, 429},
		{http.MethodPost, "/api/cors", "", true, false, 204},
		{http.MethodOptions, "/api/session", "", false, false, 405},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Origin", "https://fixture.test")
		if tc.key {
			r.Header.Set("X-Test-Key", "test")
		}
		if tc.limited {
			r.Header.Set("X-Test-Rate-Limited", "yes")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s returned %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
		for header, value := range map[string]string{
			"Access-Control-Allow-Origin":      "*",
			"Access-Control-Allow-Methods":     "POST, OPTIONS",
			"Access-Control-Allow-Headers":     "content-type, content-encoding, x-sentry-auth, authorization, sentry-trace, baggage",
			"Access-Control-Expose-Headers":    "retry-after",
			"Access-Control-Max-Age":           "86400",
			"Access-Control-Allow-Credentials": "",
		} {
			if tc.path == "/api/session" {
				value = ""
			}
			if got := w.Header().Get(header); got != value {
				t.Errorf("response %d %s = %q, want %q", tc.want, header, got, value)
			}
		}
		if tc.method == http.MethodOptions && tc.want == 204 && w.Body.Len() != 0 {
			t.Error("preflight wrote a body")
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("CORS was allowed on a public route")
		}
	}()
	router.Handle("POST /api/public", access.Public, handler, httpx.CORS())
}
