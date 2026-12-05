// Package gatewaytest is the small wire client used by the hub's test harness.
package gatewaytest

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/proto"
)

type Agent struct {
	client *http.Client
	url    string
	token  string
	conn   *websocket.Conn
	ping   func() bool
}

type Option func(*Agent)

func OnPing(fn func() bool) Option { return func(a *Agent) { a.ping = fn } }

func New(t *testing.T, client *http.Client, origin, token string, opts ...Option) *Agent {
	t.Helper()
	scheme, host, _ := strings.Cut(origin, "://")
	wsScheme := "ws"
	if scheme == "https" {
		wsScheme = "wss"
	}
	a := &Agent{url: wsScheme + "://" + host + "/api/watchet/agent/ws", token: token, client: client}
	for _, opt := range opts {
		opt(a)
	}
	t.Cleanup(a.Disconnect)
	return a
}

func (a *Agent) Connect(ctx context.Context) error {
	c, response, err := websocket.Dial(ctx, a.url, &websocket.DialOptions{
		HTTPClient: a.client, HTTPHeader: http.Header{"Authorization": {"Bearer " + a.token}},
		OnPingReceived: func(context.Context, []byte) bool { return a.ping == nil || a.ping() },
	})
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return err
	}
	c.SetReadLimit(proto.MaxFrame)
	a.conn = c
	return nil
}

func (a *Agent) Disconnect() {
	if a.conn != nil {
		_ = a.conn.CloseNow()
	}
}

func (a *Agent) Send(ctx context.Context, e proto.Envelope) error {
	raw, err := proto.Encode(e)
	if err != nil {
		return err
	}
	return a.Raw(ctx, raw)
}

func (a *Agent) Raw(ctx context.Context, raw []byte) error {
	return a.conn.Write(ctx, websocket.MessageText, raw)
}

func (a *Agent) Receive(ctx context.Context) (proto.Envelope, error) {
	_, raw, err := a.conn.Read(ctx)
	if err != nil {
		return proto.Envelope{}, err
	}
	return proto.Decode(raw)
}

// CloseCode returns the WebSocket status from a fixture connection error.
func CloseCode(err error) int { return int(websocket.CloseStatus(err)) }
