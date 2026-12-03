package conn

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/agent/spool"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS1_AGT_2_PlainTransportBypassesEnvironmentProxy(t *testing.T) {
	// net/http caches the environment proxy settings for the entire process.
	const child = "WATCHET_TEST_PLAIN_PROXY"
	if os.Getenv(child) == "" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestS1_AGT_2_PlainTransportBypassesEnvironmentProxy$")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated proxy test: %v\n%s", err, out)
		}
		return
	}
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	client, err := HTTPClient("")
	if err != nil {
		t.Fatal(err)
	}
	transport := client.Transport.(*http.Transport)
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "100.64.0.1:80" {
			address = target.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://100.64.0.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if proxied.Load() != 0 || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("plain request returned %d, proxy received %d requests", resp.StatusCode, proxied.Load())
	}
	secure, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://100.64.0.1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := transport.Proxy(secure); err != nil || got == nil || got.String() != proxy.URL {
		t.Fatalf("secure request lost environment proxy: %v, %v", got, err)
	}
}

func TestS1_AGT_5_S1_AGT_7_HandshakeAndConfig(t *testing.T) {
	ctx, cancel := clock.WithTimeout(t.Context(), clock.Real(), 5*time.Second)
	defer cancel()
	messages := make(chan proto.Envelope, 1)
	token := "wta_" + strings.Repeat("x", 43)
	var received []string
	modules := &module.Registry{}
	if err := modules.Register(module.Module{Name: "demo", ApplyConfig: func(p json.RawMessage) error {
		received = append(received, string(p))
		return errors.New("rejected")
	}}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing bearer")
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = ws.CloseNow() }()
		s := &Session{socket: ws, protocol: 1}
		hello, err := read(ctx, s)
		var parsed proto.Hello
		if err != nil || hello.Type != "hello" || json.Unmarshal(hello.Data, &parsed) != nil || parsed.Validate() != nil ||
			len(parsed.Capabilities) != 1 || parsed.Capabilities[0] != "demo" {
			t.Error("invalid hello", err)
			return
		}
		const id = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		if err := s.Send(ctx, proto.Envelope{Type: "welcome", ID: id, Re: &hello.ID, Data: json.RawMessage("{\"protocol\":1,\"config\":{\"demo\":1}}")}); err != nil {
			t.Error(err)
			return
		}
		if err := s.Send(ctx, proto.Envelope{Type: "config", ID: id, Data: json.RawMessage("{\"demo\":2,\"ignored\":3}")}); err != nil {
			t.Error(err)
			return
		}
		ack, err := read(ctx, s)
		if err != nil {
			t.Error(err)
			return
		}
		messages <- ack
	}))
	defer server.Close()
	client := Client{
		Socket: "ws" + strings.TrimPrefix(server.URL, "http"), Token: token, HTTP: server.Client(), Clock: clock.Real(),
		Hello: Hello("dev", "demo", "linux", "arm64", 1), Modules: modules,
	}
	_ = client.Connect(ctx)
	select {
	case ack := <-messages:
		if ack.Type != "ack" || ack.Re == nil || *ack.Re != "01ARZ3NDEKTSV4RRFFQ69G5FAV" {
			t.Fatal(ack)
		}
	default:
		t.Fatal("missing acknowledgement")
	}
	if strings.Join(received, ",") != "1,2" {
		t.Fatal(received)
	}
}

func TestS1_AGT_14_WelcomeFlushesSpoolBeforeLive(t *testing.T) {
	ctx, cancel := clock.WithTimeout(t.Context(), clock.Real(), 5*time.Second)
	defer cancel()
	client := &Client{
		Clock: clock.Real(), Hello: Hello("dev", "demo", "linux", "arm64", 1),
		Modules: &module.Registry{},
	}
	dir := t.TempDir()
	queue, err := spool.Open(dir, client.Clock)
	if err != nil {
		t.Fatal(err)
	}
	for _, number := range []int{1, 2} {
		e, err := client.New("report", nil, map[string]int{"n": number})
		if err != nil {
			t.Fatal(err)
		}
		if err := queue.Put(e); err != nil {
			t.Fatal(err)
		}
	}
	client.Spool, err = spool.Open(dir, client.Clock)
	if err != nil {
		t.Fatal(err)
	}
	client.Ready = func() {
		e, err := client.New("report", nil, map[string]int{"n": 3})
		if err == nil {
			err = client.Send(ctx, e)
		}
		if err != nil {
			t.Error(err)
		}
	}
	received := make(chan []int, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = ws.CloseNow() }()
		s := &Session{socket: ws, protocol: 1}
		hello, err := read(ctx, s)
		if err != nil {
			t.Error(err)
			return
		}
		welcome, err := client.New("welcome", &hello.ID, proto.Welcome{Protocol: 1, Config: json.RawMessage("{}")})
		if err == nil {
			err = s.Send(ctx, welcome)
		}
		if err != nil {
			t.Error(err)
			return
		}
		numbers := make([]int, 0, 3)
		for range 3 {
			e, err := read(ctx, s)
			var data map[string]int
			if err != nil || e.Type != "report" || json.Unmarshal(e.Data, &data) != nil {
				t.Error("unexpected report", err)
				return
			}
			numbers = append(numbers, data["n"])
		}
		received <- numbers
	}))
	defer server.Close()
	client.Socket = "ws" + strings.TrimPrefix(server.URL, "http")
	_ = client.Connect(ctx)
	select {
	case numbers := <-received:
		if numbers[0] != 1 || numbers[1] != 2 || numbers[2] != 3 {
			t.Fatal(numbers)
		}
	default:
		t.Fatal("missing reports")
	}
	if count, _ := client.Spool.Stats(); count != 2 {
		t.Fatal("sending removed unacknowledged frames")
	}
}
