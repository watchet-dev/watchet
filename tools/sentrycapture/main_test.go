package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureRedactsRequestKey(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	handler := newCapture(dir, "test", dir)
	body := []byte{0, 1, 2, 3, 255}
	request := httptest.NewRequest(http.MethodPost, "/api/1/envelope/?sentry_key=synthetic-query-key&sentry_version=7", bytes.NewReader(body))
	request.Header.Set("X-Sentry-Auth", `Sentry sentry_version=7,sentry_key = "synthetic-header-key"`)
	request.Header.Set("Content-Type", "text/plain")
	request.Header.Set("Origin", "http://127.0.0.1:8000")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("capture returned %d, want 200", response.Code)
	}
	data, err := os.ReadFile(filepath.Join(dir, "test", "request.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Method, Path, Query string
		Headers             map[string]string
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Method != "POST" || got.Path != "/api/1/envelope/" ||
		got.Query != "sentry_key=%3Ckey%3E&sentry_version=7" ||
		!strings.Contains(got.Headers["X-Sentry-Auth"], "<key>") ||
		bytes.Contains(data, []byte("synthetic-")) {
		t.Fatal("capture request metadata is incorrect or retained a key")
	}
	captured, err := os.ReadFile(filepath.Join(dir, "test", "body.bin"))
	if err != nil || !bytes.Equal(captured, body) {
		t.Fatal("capture changed the request body")
	}
	preflight := httptest.NewRecorder()
	handler.ServeHTTP(preflight, httptest.NewRequest(http.MethodOptions, "/api/1/store/", nil))
	if preflight.Code != 204 || preflight.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("preflight lacks CORS")
	}
}
