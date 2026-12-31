package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
)

const apiPath = "/api/watchet/test"

func TestS0_LOG_3_LatePanicAborts(t *testing.T) {
	t.Parallel()
	for _, flush := range []bool{false, true} {
		t.Run(strconv.FormatBool(flush), func(t *testing.T) {
			r := fixtureRouter(RouterDeps{})
			r.Handle("GET "+apiPath, access.Public, func(w http.ResponseWriter, _ *http.Request) error {
				if flush {
					if err := http.NewResponseController(w).Flush(); err != nil {
						return err
					}
				} else {
					w.WriteHeader(http.StatusAccepted)
				}
				panic("fixture")
			})
			defer func() {
				err, _ := recover().(error)
				if !errors.Is(err, http.ErrAbortHandler) {
					t.Error("committed response was not aborted")
				}
			}()
			request(r, http.MethodGet, apiPath, "localhost", "127.0.0.1:100")
		})
	}
}

func fixtureRouter(d RouterDeps) *Router {
	if d.Clock == nil {
		d.Clock = clock.NewFake(time.Unix(0, 0))
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return NewRouter(d)
}

func request(r *Router, method, path, host, peer string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Host, req.RemoteAddr = host, peer
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func noContent(w http.ResponseWriter, _ *http.Request) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func TestS0_HTTP_1_RouteRegistration(t *testing.T) {
	r := fixtureRouter(RouterDeps{})
	r.Handle("GET "+apiPath, access.Public, noContent, Hosts(AnyHost), BodyLimit(42), Confirm("test"))
	ws := r.Workspace("/api/watchet/w/{ws}")
	ws.Handle("GET /member", access.Member, noContent)
	routes := r.Routes()
	if len(routes) != 2 || routes[0] != (RouteInfo{Method: "GET", Pattern: "GET " + apiPath, Policy: "Public", HostClass: AnyHost, BodyLimit: 42, ConfirmAction: "test"}) ||
		routes[1].Pattern != "GET /api/watchet/w/{ws}/member" || routes[1].Policy != "Member" {
		t.Fatalf("route listing: %+v", routes)
	}
	for _, check := range []struct {
		name string
		run  func()
	}{
		{"zero", func() { r.Handle("POST "+apiPath, access.Policy{}, noContent) }},
		{"duplicate", func() { r.Handle("GET "+apiPath, access.Public, noContent) }},
		{"missing method", func() { r.Handle(apiPath, access.Public, noContent) }},
		{"late", func() { r.Freeze(); r.Handle("DELETE "+apiPath, access.Public, noContent) }},
	} {
		t.Run(check.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("registration did not panic")
				}
			}()
			check.run()
		})
	}
}

func TestS0_HTTP_3_CSRF(t *testing.T) {
	r := fixtureRouter(RouterDeps{Origins: func() (string, string) { return "https://hub.test", "" }})
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		r.Handle(method+" "+apiPath, access.Public, noContent)
		for _, tc := range []struct {
			site, origin string
			want         int
		}{
			{"same-origin", "https://hub.test", 204},
			{"cross-site", "https://hub.test", 403},
			{"same-site", "https://other.test", 403},
			{"", "", 204},
			{"", "https://hub.test", 204},
			{"", "https://other.test", 403},
			{"", "null", 403},
		} {
			req := httptest.NewRequest(method, "https://hub.test"+apiPath, nil)
			req.Header.Set("Sec-Fetch-Site", tc.site)
			req.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want || tc.want == 403 && !strings.Contains(w.Body.String(), `"code":"cross_origin"`) {
				t.Fatalf("%s site=%s origin=%s: %d", method, tc.site, tc.origin, w.Code)
			}
		}
	}
}

func TestS0_HTTP_8_S0_HTTP_9_S0_HTTP_10_S0_HTTP_17_ErrorsAndHeaders(t *testing.T) {
	r := fixtureRouter(RouterDeps{Origins: func() (string, string) { return "https://hub.test", "" }})
	r.Handle("GET /{path...}", access.Public, noContent)
	r.Handle("GET "+apiPath, access.Public, func(http.ResponseWriter, *http.Request) error { return errors.New("submitted value") })
	r.Handle("POST "+apiPath, access.Public, noContent)
	r.Handle("DELETE /api/watchet/delete", access.Public, noContent)
	for _, tc := range []struct {
		method, path, host string
		status             int
		code               string
	}{
		{"GET", apiPath, "hub.test", 500, "internal"},
		{"GET", "/api/watchet/missing", "hub.test", 404, "not_found"},
		{"PUT", apiPath, "hub.test", 405, "method_not_allowed"},
		{"OPTIONS", apiPath, "hub.test", 405, "method_not_allowed"},
		{"HEAD", "/api/watchet/delete", "hub.test", 405, ""},
		{"GET", apiPath, "foreign.test", 421, ""},
		{"POST", apiPath, "hub.test", 204, ""},
	} {
		req := httptest.NewRequest(tc.method, "https://"+tc.host+tc.path, nil)
		req.Header.Set("X-Request-Id", "provided")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("%s %s: status %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
		h := w.Header()
		for key, value := range map[string]string{
			"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff",
			"Referrer-Policy": "same-origin", "X-Frame-Options": "DENY", "Strict-Transport-Security": "max-age=31536000",
		} {
			if h.Get(key) != value {
				t.Errorf("%s = %s", key, h.Get(key))
			}
		}
		if id := h.Get("X-Request-Id"); len(id) != 26 {
			t.Fatalf("request ID = %q", id)
		}
		for key := range h {
			if strings.HasPrefix(key, "Access-Control-") {
				t.Fatalf("CORS response %s", key)
			}
		}
		if tc.status == 405 && h.Get("Allow") == "" {
			t.Fatal("missing Allow")
		}
		if tc.code == "" {
			if w.Body.Len() != 0 {
				t.Fatalf("unexpected body: %s", w.Body)
			}
			continue
		}
		var body map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body) != 3 ||
			string(body["code"]) != `"`+tc.code+`"` || string(body["request_id"]) != `"`+h.Get("X-Request-Id")+`"` {
			t.Fatalf("unexpected error body: %s (%v)", w.Body, err)
		}
		if tc.status == 500 && string(body["message"]) != `"internal error"` {
			t.Fatal("internal details exposed")
		}
	}
	first := request(r, "GET", apiPath, "hub.test", "127.0.0.1:1").Header().Get("X-Request-Id")
	second := request(r, "GET", apiPath, "hub.test", "127.0.0.1:1").Header().Get("X-Request-Id")
	if first == second {
		t.Fatal("request ID reused")
	}
}

func TestS0_HTTP_11_Host(t *testing.T) {
	public, machine := "https://hub.test", "https://machine.test:9443"
	r := fixtureRouter(RouterDeps{Origins: func() (string, string) { return public, machine }})
	r.Handle("GET "+apiPath, access.Public, noContent)
	r.Handle("GET /api/watchet/machine", access.Public, noContent, Hosts(MachineHost))
	r.Handle("GET /api/watchet/health", access.Public, noContent, Hosts(AnyHost))
	r.Handle("GET /{path...}", access.Public, noContent)
	for _, tc := range []struct {
		path, host, peer string
		want             int
	}{
		{apiPath, "HUB.TEST:443", "192.0.2.10:100", 204},
		{apiPath, "machine.test:9443", "192.0.2.10:100", 404},
		{"/api/watchet/health", "machine.test:9443", "192.0.2.10:100", 204},
		{"/api/watchet/machine", "machine.test:9443", "192.0.2.10:100", 204},
		{apiPath, "machine.test", "192.0.2.10:100", 421},
		{apiPath, "localhost:8090", "127.0.0.2:10", 204},
		{apiPath, "[::1]:8090", "[::1]:10", 204},
		{apiPath, "127.0.0.9:8090", "192.0.2.10:100", 421},
		{apiPath, "foreign.test", "127.0.0.1:100", 421},
		{"/", "machine.test:9443", "192.0.2.10:100", 404},
	} {
		if w := request(r, "GET", tc.path, tc.host, tc.peer); w.Code != tc.want {
			t.Fatalf("%s from %s %s: %d", tc.host, tc.peer, tc.path, w.Code)
		}
	}
	// A localhost public URL behind Docker port publishing: the peer is the bridge gateway.
	public, machine = "http://localhost:9090", ""
	if w := request(r, "GET", apiPath, "localhost:9090", "172.17.0.1:100"); w.Code != 204 {
		t.Fatalf("configured localhost host from a bridge peer: %d", w.Code)
	}
	if w := request(r, "GET", apiPath, "127.0.0.1:9090", "172.17.0.1:100"); w.Code != 421 {
		t.Fatalf("other loopback host from a bridge peer: %d", w.Code)
	}
	// Before a public URL is known every host is served.
	public = ""
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", apiPath, 204},
		{"GET", "/api/watchet/health", 204},
		{"GET", "/setup", 204},
	} {
		if w := request(r, tc.method, tc.path, "foreign.test", "192.0.2.10:100"); w.Code != tc.want {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
	}
}

func TestS0_HTTP_13_ClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("2001:db8:1::/64")}
	for _, tc := range []struct {
		peer  string
		lines []string
		want  string
	}{
		{"192.0.2.1:99", []string{"192.0.2.2"}, "192.0.2.1"},
		{"127.0.0.1:99", []string{"192.0.2.3, 192.0.2.4", "127.0.0.3, 2001:db8:1::1"}, "192.0.2.4"},
		{"127.0.0.1:99", []string{"127.0.0.4, 2001:db8:1::1"}, "127.0.0.4"},
		{"127.0.0.1:99", []string{"garbage, 127.0.0.3"}, "127.0.0.1"},
		{"127.0.0.1:99", []string{"garbage,  2001:db8:2::1"}, "2001:db8:2::1"},
		{"[::ffff:127.0.0.1]:99", nil, "127.0.0.1"},
	} {
		r := fixtureRouter(RouterDeps{TrustedProxies: trusted})
		r.Handle("GET "+apiPath, access.Public, func(w http.ResponseWriter, r *http.Request) error {
			if got := ClientIP(r.Context()).String(); got != tc.want {
				t.Errorf("%s: client=%s, want %s", tc.peer, got, tc.want)
			}
			return noContent(w, r)
		})
		req := httptest.NewRequest("GET", apiPath, nil)
		req.RemoteAddr = tc.peer
		req.Header["X-Forwarded-For"] = tc.lines
		req.Header.Set("X-Forwarded-Host", "foreign.test")
		req.Header.Set("X-Forwarded-Proto", "http")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 204 {
			t.Fatalf("status: %d", w.Code)
		}
	}
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *deadlineRecorder) SetWriteDeadline(t time.Time) error { w.deadline = t; return nil }

func TestS0_HTTP_14_ServerDeadlines(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	r := fixtureRouter(RouterDeps{Clock: f})
	r.Handle("GET "+apiPath, access.Public, func(w http.ResponseWriter, req *http.Request) error {
		if deadline, ok := req.Context().Deadline(); !ok || !deadline.Equal(f.Now().Add(15*time.Second)) {
			t.Fatal("API request deadline missing")
		}
		return noContent(w, req)
	}, LongWrite(10*time.Minute))
	r.Handle("GET /plain", access.Public, noContent)
	s := NewServer("localhost:8090", r)
	if s.ReadHeaderTimeout != 10*time.Second || s.ReadTimeout != 30*time.Second || s.WriteTimeout != 60*time.Second ||
		s.IdleTimeout != 120*time.Second || s.MaxHeaderBytes != 16<<10 {
		t.Fatal("server limits differ")
	}
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(w, httptest.NewRequest("GET", apiPath, nil))
	if w.Code != 204 || !w.deadline.Equal(f.Now().Add(10*time.Minute)) {
		t.Fatal("route long-write deadline missing")
	}
	w.deadline = time.Time{}
	r.ServeHTTP(w, httptest.NewRequest("GET", "/plain", nil))
	if !w.deadline.IsZero() {
		t.Fatal("long-write affected another route")
	}
}

func TestS0_HTTP_14_DeadlineAnswersBusy(t *testing.T) {
	for _, tc := range []struct {
		name string
		wait time.Duration
		err  error
		want int
	}{
		{"a failure in time", 14 * time.Second, errors.New("query failed"), 500},
		{"a query stopped by the deadline", 15 * time.Second, errors.New("interrupted"), 503},
		{"an answer of the handler", 15 * time.Second, &Error{
			Status: 504, Code: "agent_timeout", Message: "no answer", AgentTimeout: &AgentTimeoutDetails{},
		}, 504},
	} {
		f := clock.NewFake(time.Unix(0, 0))
		r := fixtureRouter(RouterDeps{Clock: f})
		r.Handle("GET "+apiPath, access.Public, func(_ http.ResponseWriter, req *http.Request) error {
			f.Advance(tc.wait)
			if tc.wait == 15*time.Second {
				<-req.Context().Done()
			}
			return tc.err
		})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", apiPath, nil))
		if w.Code != tc.want || tc.want == 503 && w.Header().Get("Retry-After") != "1" {
			t.Errorf("%s = %d, retry %q, want %d", tc.name, w.Code, w.Header().Get("Retry-After"), tc.want)
		}
	}
}

func TestS0_HTTP_15_S0_HTTP_18_CredentialsAndWorkspaceVisibility(t *testing.T) {
	lookups, cookies, machines, cleanups := 0, 0, 0, 0
	r := fixtureRouter(RouterDeps{
		Authenticate: func(req *http.Request) (*http.Request, Identity, error) {
			cookies++
			if req.Header.Get("Authorization") != "" {
				t.Fatal("browser policy saw bearer credentials")
			}
			value := req.Header.Get("Cookie")
			return req, Identity{SignedIn: value != "", Admin: value == "admin=1"}, nil
		},
		AuthenticateMachine: func(req *http.Request, kind string) (*http.Request, func(), error) {
			machines++
			if req.Header.Get("Cookie") != "" || kind != "metrics" {
				t.Fatal("machine policy saw cookie or incorrect kind")
			}
			if req.Header.Get("Authorization") != "Bearer fixture" {
				return req, nil, errors.New("invalid")
			}
			return req, func() { cleanups++ }, nil
		},
		ResolveWorkspace: func(req *http.Request, slug string) (*http.Request, WorkspaceAccess, error) {
			lookups++
			switch slug {
			case "exists":
				return req, WorkspaceAccess{Found: true}, nil
			case "member":
				return req, WorkspaceAccess{Found: true, Member: true}, nil
			case "developer":
				return req, WorkspaceAccess{Found: true, Member: true, Developer: true}, nil
			case "deleted":
				return req, WorkspaceAccess{Found: true, Member: true, Developer: true, Status: "deleted"}, nil
			case "suspended":
				return req, WorkspaceAccess{Found: true, Member: true, Developer: true, Status: "suspended"}, nil
			default:
				return req, WorkspaceAccess{}, nil
			}
		},
	})
	r.Workspace("/w/{ws}").Handle("GET /member", access.Member, noContent)
	r.Workspace("/w/{ws}").Handle("POST /developer", access.Developer, noContent)
	r.Workspace("/w/{ws}").Handle("POST /admin", access.Admin, noContent)
	r.Handle("GET "+apiPath, access.Session, noContent)
	r.Handle("POST /api/machine", access.Machine("metrics"), noContent)
	serve := func(method, path, cookie, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Authorization", bearer)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		if strings.HasPrefix(path, "/w/") {
			req.Header.Del("Sec-Fetch-Site")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	if w := serve("GET", "/w/exists/member", "", ""); w.Code != 401 || lookups != 0 {
		t.Fatal("anonymous request reached workspace resolver")
	}
	if w := serve("GET", apiPath, "", "Bearer fixture"); w.Code != 401 {
		t.Fatal("session route accepted bearer credentials")
	}
	if w := serve("POST", "/api/machine", "user=1", ""); w.Code != 401 {
		t.Fatal("machine route accepted cookie")
	}
	if w := serve("POST", "/api/machine", "user=1", "Bearer fixture"); w.Code != 204 || cookies != 2 || machines != 2 || cleanups != 1 {
		t.Fatal("credential check or machine cleanup failed")
	}
	first := serve("GET", "/w/exists/member", "user=1", "")
	for _, slug := range []string{"missing", "deleted"} {
		w := serve("GET", "/w/"+slug+"/member", "user=1", "")
		if first.Code != 404 || w.Code != 404 || strings.ReplaceAll(first.Body.String(), first.Header().Get("X-Request-Id"), "ID") != strings.ReplaceAll(w.Body.String(), w.Header().Get("X-Request-Id"), "ID") {
			t.Fatal("workspace visibility leaked")
		}
	}
	for _, tc := range []struct {
		method, path, cookie string
		want                 int
	}{
		{"GET", "/w/member/member", "user=1", 204},
		{"GET", "/w/exists/member", "admin=1", 403},
		{"POST", "/w/member/developer", "user=1", 403},
		{"POST", "/w/developer/developer", "user=1", 204},
		{"POST", "/w/suspended/developer", "user=1", 409},
		{"POST", "/w/suspended/admin", "admin=1", 204},
		{"POST", "/w/deleted/admin", "admin=1", 409},
	} {
		if w := serve(tc.method, tc.path, tc.cookie, ""); w.Code != tc.want {
			t.Fatalf("%s %s: %d", tc.method, tc.path, w.Code)
		}
	}
}

func TestS0_LOG_2_S0_LOG_3_RequestLogs(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	var log bytes.Buffer
	r := fixtureRouter(RouterDeps{Clock: f, Log: slog.New(slog.NewTextHandler(&log, nil))})
	r.Handle("GET /api/fast", access.Public, noContent)
	r.Handle("GET /api/slow/{tag}", access.Public, func(w http.ResponseWriter, req *http.Request) error {
		f.Advance(time.Second + time.Millisecond)
		return noContent(w, req)
	})
	r.Handle("GET /api/fail/{tag}", access.Public, func(http.ResponseWriter, *http.Request) error { return errors.New("fixture error") })
	r.Handle("GET /api/panic", access.Public, func(http.ResponseWriter, *http.Request) error { panic("sensitive panic detail") })
	for _, path := range []string{"/api/fast", "/api/slow/private?query=hidden", "/api/fail/private", "/api/panic", "/api/fast"} {
		w := request(r, "GET", path, "example.test", "192.0.2.1:99")
		if strings.Contains(path, "fail") || strings.Contains(path, "panic") {
			if w.Code != 500 {
				t.Fatalf("status: %d", w.Code)
			}
		} else if w.Code != 204 {
			t.Fatalf("status: %d", w.Code)
		}
	}
	output := log.String()
	if strings.Count(output, "HTTP request") != 3 || strings.Contains(output, "/api/fast") || strings.Contains(output, "private") || strings.Contains(output, "hidden") ||
		strings.Contains(output, "sensitive panic detail") || !strings.Contains(output, "stack=") || !strings.Contains(output, "/api/slow/{tag}") ||
		!strings.Contains(output, "/api/fail/{tag}") || !strings.Contains(output, "ip=192.0.2.1") || !strings.Contains(output, "duration_ms=1001") || !strings.Contains(output, "request_id=") {
		t.Fatal("request log fields or redaction differ")
	}
}

func FuzzClientIP(f *testing.F) {
	f.Add("203.0.113.4, 127.0.0.2", "127.0.0.3")
	f.Add("bad, 127.0.0.1", "")
	f.Add("127.0.0.2, 127.0.0.3", "127.0.0.4")
	f.Fuzz(func(t *testing.T, first, second string) {
		peer := netip.MustParseAddr("127.0.0.1")
		trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
		got := forwardedIP(peer, []string{first, second}, trusted)
		list := strings.Split(first+","+second, ",")
		want := peer
		for i := len(list) - 1; i >= 0; i-- {
			ip, err := netip.ParseAddr(strings.TrimSpace(list[i]))
			if err != nil || ip.Zone() != "" {
				want = peer
				break
			}
			want = ip.Unmap()
			if !trusted[0].Contains(want) {
				break
			}
		}
		if got != want {
			t.Fatalf("invalid client IP: %v", got)
		}
	})
}

func FuzzHost(f *testing.F) {
	f.Add("HUB.TEST:443", "127.0.0.1")
	f.Add("localhost", "192.0.2.1")
	f.Add("machine.test", "::1")
	f.Fuzz(func(t *testing.T, host, peer string) {
		addr, _ := netip.ParseAddr(peer)
		ok, _ := classifyHost(host, "https://hub.test", "https://machine.test", addr.Unmap())
		if ok && !slices.Contains([]string{"hub.test", "machine.test"}, NormalizeHost(host, "https")) &&
			(!addr.Unmap().IsLoopback() || !isLoopback(host)) {
			t.Fatal("accepted unexpected host")
		}
	})
}

func TestS0_HTTP_9_S0_HTTP_10_S0_HTTP_11_ResponsePolicy(t *testing.T) {
	r := fixtureRouter(RouterDeps{Origins: func() (string, string) { return "https://hub.test", "https://machine.test" }})
	r.Handle("GET /api/mixed", access.Public, func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "public")
		return nil
	}, Hosts(MachineHost))
	r.Handle("POST /api/mixed", access.Public, noContent)
	for _, host := range []string{"hub.test", "machine.test"} {
		w := request(r, "GET", "/api/mixed", host, "192.0.2.1:10")
		if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("protected headers were overridden for %s", host)
		}
	}
	w := request(r, "OPTIONS", "/api/mixed", "machine.test", "192.0.2.1:10")
	if w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("machine host allowed methods: status=%d, Allow=%s", w.Code, w.Header().Get("Allow"))
	}
	if got := request(r, "GET", "/api/mixed", "[hub.test]:443", "192.0.2.1:10"); got.Code != 421 {
		t.Fatalf("invalid bracketed DNS name: %d", got.Code)
	}
}

func TestS0_HTTP_8_RetryAfterAndConfirmHeader(t *testing.T) {
	r := fixtureRouter(RouterDeps{})
	r.Handle("POST "+apiPath, access.Public, func(_ http.ResponseWriter, req *http.Request) error {
		if ConfirmToken(req.Context()) != "fixture" || RequestID(req.Context()) == "" {
			t.Fatal("request metadata missing")
		}
		return &Error{Status: 429, Code: "rate_limited", Message: "try again", RetryAfter: time.Second + 1}
	})
	req := httptest.NewRequest("POST", apiPath, nil)
	req.Header.Set("X-Watchet-Confirm", "fixture")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 429 || w.Header().Get("Retry-After") != "2" {
		t.Fatalf("retry response: %d, %s", w.Code, w.Header().Get("Retry-After"))
	}
}

func TestS21_PUB_3_SharedAnswerLooksUpNobody(t *testing.T) {
	r := fixtureRouter(RouterDeps{Authenticate: func(req *http.Request) (*http.Request, Identity, error) {
		if req.Header.Get("Cookie") != "" {
			t.Error("a session was looked up for an answer that is one for everybody")
		}
		return req, Identity{}, nil
	}})
	r.Handle("GET "+apiPath, access.Public, noContent, Shared())
	req := httptest.NewRequest("GET", apiPath, nil)
	req.Header.Set("Cookie", "session=made-up")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatalf("shared answer: %d", w.Code)
	}
}
