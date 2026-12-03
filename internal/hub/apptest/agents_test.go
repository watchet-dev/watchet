package apptest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnrollFixtureUsesHTTPContracts(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Error(r.Method)
		}
		switch r.URL.Path {
		case "/api/watchet/auth/login":
			_, _ = io.WriteString(w, "{}")
		case "/api/watchet/w/ws/servers":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, "{\"enroll_code\":\"fixture-code\"}")
		case "/api/watchet/agent/enroll":
			var body struct{ Code, Hostname string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Code != "fixture-code" || body.Hostname != "test" {
				t.Error("unexpected enrollment request")
			}
			_, _ = io.WriteString(w, "{\"server_id\":\"server\",\"token\":\"fixture-token\"}")
		default:
			t.Error("unexpected route", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	h := &Hub{t: t, server: s}
	id, token := h.Enroll(t, "ws")
	if id != "server" || token != "fixture-token" {
		t.Fatal("enrollment response was not decoded")
	}
}
