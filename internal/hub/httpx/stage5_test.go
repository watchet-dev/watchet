package httpx

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
)

func TestS5_HTTP_1_LongRead(t *testing.T) {
	r := fixtureRouter(RouterDeps{Clock: clock.Real()})
	body := func(w http.ResponseWriter, r *http.Request) error {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return &Error{Status: 400, Code: "bad_request", Message: "body timed out"}
		}
		w.WriteHeader(204)
		return nil
	}
	r.Handle("POST /api/watchet/ordinary", access.Public, body, RawBody())
	r.Handle("POST /api/watchet/streaming", access.Public, body, RawBody(), LongRead(2*time.Second))
	s := httptest.NewUnstartedServer(r)
	s.Config.ReadTimeout = time.Second
	s.Start()
	defer s.Close()
	for _, test := range []struct{ path, status string }{
		{"ordinary", "400"}, {"streaming", "204"},
	} {
		t.Run(test.path, func(t *testing.T) {
			conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", s.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			_, err = io.WriteString(conn, "POST /api/watchet/"+test.path+" HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\nContent-Length: 2\r\n\r\nA")
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(1500 * time.Millisecond)
			_, _ = io.WriteString(conn, "B")
			res, err := io.ReadAll(conn)
			if err != nil || !strings.HasPrefix(string(res), "HTTP/1.1 "+test.status+" ") {
				t.Fatalf("response = %q, %v", res, err)
			}
		})
	}
}

func TestS5_HTTP_2_StorageErrorCodes(t *testing.T) {
	for _, test := range []struct {
		status int
		code   string
	}{
		{411, "length_required"}, {503, "agent_offline"}, {507, "storage_quota"}, {507, "storage_reserve"}, {507, "target_full"},
	} {
		t.Run(test.code, func(t *testing.T) {
			r := fixtureRouter(RouterDeps{})
			r.Handle("GET "+apiPath, access.Public, func(http.ResponseWriter, *http.Request) error {
				return &Error{Status: test.status, Code: test.code, Message: "fixture refusal"}
			})
			w := request(r, "GET", apiPath, "localhost", "127.0.0.1:100")
			if w.Code != test.status || !strings.Contains(w.Body.String(), `"code":"`+test.code+`"`) {
				t.Fatalf("response = %d %s", w.Code, w.Body.String())
			}
		})
	}
}
