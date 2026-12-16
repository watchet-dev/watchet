package apptest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// TelegramRequest is one request received by the fake Bot API.
type TelegramRequest struct {
	Path string
	Body json.RawMessage
}

// TelegramReply scripts the answer to one request.
type TelegramReply struct {
	Status     int // HTTP status, 200 when zero
	Body       string
	RetryAfter int  // seconds; with Status 429 builds the Bot API error body
	Hang       bool // block until Release or the request ends
}

// Telegram is a fake Telegram Bot API on a loopback listener.
type Telegram struct {
	server  *httptest.Server
	mu      sync.Mutex
	reqs    []TelegramRequest
	replies []TelegramReply
	release chan struct{}
	once    sync.Once
}

// WithTelegram starts a fake Bot API and points WATCHET_TELEGRAM_API_URL at it.
func WithTelegram() Option {
	return func(h *Hub) {
		tg := &Telegram{release: make(chan struct{})}
		tg.server = httptest.NewServer(http.HandlerFunc(tg.serve))
		h.t.Cleanup(func() { tg.Release(); tg.server.Close() })
		h.telegram = tg
		h.env["WATCHET_TELEGRAM_API_URL"] = tg.server.URL
	}
}

// Telegram returns the fake Bot API installed by WithTelegram.
func (h *Hub) Telegram() *Telegram { return h.telegram }

// Delivered counts the notifications the hub has recorded as sent. A scenario waits for it before its next step:
// a request the Bot API has already seen may still be retried (see Messages), and an undelivered opening message
// changes how the hub words the recovery.
func (h *Hub) Delivered(t *testing.T) int {
	t.Helper()
	return len(h.Read(t, `SELECT 1 FROM notifications_log WHERE state='sent'`))
}

// URL is the fake API base URL.
func (t *Telegram) URL() string { return t.server.URL }

// Script queues replies used in order; later requests get a plain ok reply.
func (t *Telegram) Script(replies ...TelegramReply) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.replies = append(t.replies, replies...)
}

// Requests returns a copy of every request received so far.
func (t *Telegram) Requests() []TelegramRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]TelegramRequest(nil), t.reqs...)
}

// Messages returns the distinct texts of the sendMessage requests, oldest first. A test that moves the fake clock
// fast can outrun a send's 15 s timeout (slow under -race); the hub then retries it with the same text, which is
// one message, not two.
func (t *Telegram) Messages() []string {
	var texts []string
	seen := map[string]bool{}
	for _, request := range t.Requests() {
		var body struct{ Text string }
		if strings.HasSuffix(request.Path, "/sendMessage") && json.Unmarshal(request.Body, &body) == nil && !seen[body.Text] {
			seen[body.Text] = true
			texts = append(texts, body.Text)
		}
	}
	return texts
}

// Release unblocks every hanging reply.
func (t *Telegram) Release() { t.once.Do(func() { close(t.release) }) }

func (t *Telegram) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	t.mu.Lock()
	t.reqs = append(t.reqs, TelegramRequest{Path: r.URL.Path, Body: body})
	reply := TelegramReply{Body: `{"ok":true,"result":{}}`}
	if len(t.replies) > 0 {
		reply, t.replies = t.replies[0], t.replies[1:]
	}
	t.mu.Unlock()
	if reply.Hang {
		select {
		case <-t.release:
		case <-r.Context().Done():
			return
		}
	}
	status := reply.Status
	if status == 0 {
		status = http.StatusOK
	}
	if reply.Body == "" && reply.RetryAfter > 0 {
		b, _ := json.Marshal(map[string]any{
			"ok": false, "error_code": status, "description": "Too Many Requests: retry later",
			"parameters": map[string]int{"retry_after": reply.RetryAfter},
		})
		reply.Body = string(b)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, reply.Body)
}

type fakeNet struct{ online atomic.Bool }

func (n *fakeNet) dial(context.Context, string, string) (net.Conn, error) {
	if !n.online.Load() {
		return nil, errors.New("fake network offline")
	}
	c, peer := net.Pipe()
	_ = peer.Close()
	return c, nil
}

// WithFakeNet replaces the netcheck dialer: every dial succeeds while online.
func WithFakeNet(online bool) Option {
	return func(h *Hub) {
		h.net = &fakeNet{}
		h.net.online.Store(online)
	}
}

// SetOnline flips the fake network installed by WithFakeNet.
func (h *Hub) SetOnline(online bool) {
	if h.net == nil {
		h.t.Fatal("apptest: SetOnline needs WithFakeNet")
	}
	h.net.online.Store(online)
}
