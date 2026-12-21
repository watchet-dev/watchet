package apptest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TelegramRequest is one request received by the fake Bot API; MessageID is the message_id it gave a sendMessage
// answered with its default reply.
type TelegramRequest struct {
	Path      string
	Body      json.RawMessage
	MessageID int64
}

// TelegramReply scripts the answer to one request.
type TelegramReply struct {
	Status     int // HTTP status, 200 when zero
	Body       string
	RetryAfter int  // seconds; with Status 429 builds the Bot API error body
	Hang       bool // block until Release or the request ends
}

// TelegramBot is the username the fake getMe reports.
const TelegramBot = "watchet_test_bot"

// Telegram is a fake Telegram Bot API on a loopback listener. getMe and getUpdates serve the hub's own bot; they
// are scripted apart from the other methods and not recorded in Requests.
type Telegram struct {
	server  *httptest.Server
	mu      sync.Mutex
	reqs    []TelegramRequest
	replies []TelegramReply
	me      []TelegramReply
	polls   []TelegramReply
	updates []json.RawMessage // unconfirmed updates, oldest first
	nextID  int64
	nextMsg int64
	pushed  chan struct{} // closed when an update is queued
	release chan struct{}
	once    sync.Once
}

// WithTelegram starts a fake Bot API and points WATCHET_TELEGRAM_API_URL at it.
func WithTelegram() Option {
	return func(h *Hub) {
		tg := &Telegram{release: make(chan struct{}), pushed: make(chan struct{}), nextID: 1, nextMsg: 100}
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

// ScriptMe queues answers to getMe; later calls report TelegramBot with the id the token starts with.
func (t *Telegram) ScriptMe(replies ...TelegramReply) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.me = append(t.me, replies...)
}

// ScriptPoll queues answers to getUpdates; later polls return the queued updates.
func (t *Telegram) ScriptPoll(replies ...TelegramReply) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.polls = append(t.polls, replies...)
}

// TelegramMessage is a message sent to the hub's bot.
type TelegramMessage struct {
	Chat      int64
	Group     string // the group's title; "" for a private chat
	From      string // the sender's first name
	Language  string // the sender's language_code
	Text      string
	MigrateTo int64 // a group became the supergroup with this chat ID
}

// Push queues a message for the bot's next poll and returns its update ID.
func (t *Telegram) Push(m TelegramMessage) int64 {
	chat := map[string]any{"id": m.Chat, "type": "private", "first_name": m.From}
	if m.Group != "" {
		chat = map[string]any{"id": m.Chat, "type": "group", "title": m.Group}
	}
	message := map[string]any{
		"message_id": 1, "date": 0, "chat": chat, "text": m.Text,
		"from": map[string]any{"id": 7, "is_bot": false, "first_name": m.From, "language_code": m.Language},
	}
	if m.MigrateTo != 0 {
		message["migrate_to_chat_id"] = m.MigrateTo
	}
	raw, _ := json.Marshal(message)
	return t.PushRaw(string(raw))
}

// PushRaw queues an update whose message is the given JSON value and returns its update ID.
func (t *Telegram) PushRaw(message string) int64 { return t.push("message", json.RawMessage(message)) }

// TelegramPress is a press of an inline button on a message of the bot in a group.
type TelegramPress struct {
	ID        string // the press's callback query ID
	Chat      int64
	MessageID int64
	Data      string
	From      string // the presser's first name
	Last      string
	Username  string
	Language  string
	// Text and Entities are the message's; an empty Text is a message Telegram no longer shows the bot.
	Text     string
	Entities json.RawMessage
	Keyboard json.RawMessage // the message's reply_markup
}

// Press queues a button press for the bot's next poll and returns its update ID.
func (t *Telegram) Press(p TelegramPress) int64 {
	message := map[string]any{"message_id": p.MessageID, "date": 0, "chat": map[string]any{"id": p.Chat, "type": "group", "title": "Ops"}}
	if p.Text != "" {
		message["date"], message["text"] = 1, p.Text
		if p.Entities != nil {
			message["entities"] = p.Entities
		}
		if p.Keyboard != nil {
			message["reply_markup"] = p.Keyboard
		}
	}
	return t.push("callback_query", map[string]any{
		"id": p.ID, "chat_instance": "1", "data": p.Data, "message": message,
		"from": map[string]any{
			"id": 77, "is_bot": false, "first_name": p.From, "last_name": p.Last, "username": p.Username,
			"language_code": p.Language,
		},
	})
}

func (t *Telegram) push(kind string, value any) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	id := t.nextID
	t.nextID++
	raw, _ := json.Marshal(map[string]any{"update_id": id, kind: value})
	t.updates = append(t.updates, raw)
	close(t.pushed)
	t.pushed = make(chan struct{})
	return id
}

// Pending counts the updates the bot has not confirmed yet.
func (t *Telegram) Pending() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.updates)
}

// Replies returns the plain-text messages the hub's bot sent to a chat, oldest first.
func (t *Telegram) Replies(chat int64) []string {
	var texts []string
	for _, request := range t.Requests() {
		var body struct {
			ChatID    int64  `json:"chat_id"`
			Text      string `json:"text"`
			ParseMode string `json:"parse_mode"`
		}
		if strings.HasSuffix(request.Path, "/sendMessage") && json.Unmarshal(request.Body, &body) == nil &&
			body.ParseMode == "" && body.ChatID == chat {
			texts = append(texts, body.Text)
		}
	}
	return texts
}

// Release unblocks every hanging reply.
func (t *Telegram) Release() { t.once.Do(func() { close(t.release) }) }

func (t *Telegram) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	switch {
	case strings.HasSuffix(r.URL.Path, "/getMe"):
		t.getMe(w, r.URL.Path)
		return
	case strings.HasSuffix(r.URL.Path, "/getUpdates"):
		t.getUpdates(w, r, body)
		return
	}
	t.mu.Lock()
	request := TelegramRequest{Path: r.URL.Path, Body: body}
	reply := TelegramReply{Body: `{"ok":true,"result":{}}`}
	if len(t.replies) > 0 {
		reply, t.replies = t.replies[0], t.replies[1:]
	} else if strings.HasSuffix(r.URL.Path, "/sendMessage") {
		request.MessageID = t.nextMsg
		t.nextMsg++
		reply.Body = `{"ok":true,"result":{"message_id":` + strconv.FormatInt(request.MessageID, 10) + `}}`
	}
	t.reqs = append(t.reqs, request)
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

func writeReply(w http.ResponseWriter, reply TelegramReply) {
	status := reply.Status
	if status == 0 {
		status = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, reply.Body)
}

func (t *Telegram) getMe(w http.ResponseWriter, path string) {
	t.mu.Lock()
	var scripted *TelegramReply
	if len(t.me) > 0 {
		scripted = &t.me[0]
		t.me = t.me[1:]
	}
	t.mu.Unlock()
	if scripted != nil {
		writeReply(w, *scripted)
		return
	}
	id, _, _ := strings.Cut(strings.TrimPrefix(path[strings.Index(path, "/bot"):], "/bot"), ":")
	writeReply(w, TelegramReply{Body: `{"ok":true,"result":{"id":` + id + `,"is_bot":true,"first_name":"Watchet","username":"` + TelegramBot + `"}}`})
}

// getUpdates drops the updates the offset confirms and returns the rest, waiting briefly for one when there is
// none, as a long poll does.
func (t *Telegram) getUpdates(w http.ResponseWriter, r *http.Request, body []byte) {
	var poll struct{ Offset, Limit int64 }
	_ = json.Unmarshal(body, &poll)
	t.mu.Lock()
	if len(t.polls) > 0 {
		reply := t.polls[0]
		t.polls = t.polls[1:]
		t.mu.Unlock()
		writeReply(w, reply)
		return
	}
	t.confirm(poll.Offset)
	pushed := t.pushed
	waiting := len(t.updates) == 0
	t.mu.Unlock()
	if waiting {
		select {
		case <-pushed:
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	t.mu.Lock()
	result := append([]json.RawMessage{}, t.updates...)
	t.mu.Unlock()
	if poll.Limit > 0 && int64(len(result)) > poll.Limit {
		result = result[:poll.Limit]
	}
	raw, _ := json.Marshal(map[string]any{"ok": true, "result": result})
	writeReply(w, TelegramReply{Body: string(raw)})
}

func (t *Telegram) confirm(offset int64) {
	kept := t.updates[:0]
	for _, raw := range t.updates {
		var u struct {
			ID int64 `json:"update_id"`
		}
		if json.Unmarshal(raw, &u) == nil && u.ID >= offset {
			kept = append(kept, raw)
		}
	}
	t.updates = kept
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
