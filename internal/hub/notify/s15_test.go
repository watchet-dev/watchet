package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// TestS15_LIM_1_SkipIsNotRetried checks that a send the notifier refuses by the hub's own rule is skipped with its
// code, counts no attempt and is not tried again; a test send answers the same code.
func TestS15_LIM_1_SkipIsNotRetried(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("over", nil, "a", "opened", 0)
	calls := 0
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		calls++
		return &Skip{Code: "email_limit_hub"}
	}, Network{})
	s.pass(t.Context())
	if r := f.status("over"); r.state != "skipped" || r.detail != "email_limit_hub" || r.attempts != 0 || r.next != 0 {
		t.Fatalf("delivery = %+v", r)
	}
	s.pass(t.Context())
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	result, err := s.TestSend(t.Context(), nil, "a", nil)
	if err != nil || result.OK || result.Error != "email_limit_hub" {
		t.Fatalf("test = %+v, %v", result, err)
	}
	var status string
	if err := f.db.Reader().QueryRowContext(t.Context(), `SELECT last_status FROM notification_channels WHERE id = 'a'`).
		Scan(&status); err != nil || status != "" {
		t.Fatalf("channel status = %q, %v", status, err)
	}
}

// TestS15_CH_2_ShortValueKeepsTheError checks that a config value under four characters, such as a header value
// of 1, is masked in an error text only where it stands alone, so `webhook: HTTP 401` stays readable.
func TestS15_CH_2_ShortValueKeepsTheError(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{"headers":{"X-Flag":"1"},"token":"sekrit-value"}`)
	s := f.sender(func(context.Context, json.RawMessage, Message) error {
		return errors.New("webhook: HTTP 401 for sekrit-value, flag 1")
	}, Network{})
	result, err := s.TestSend(t.Context(), nil, "a", nil)
	if err != nil || result.Error != "webhook: HTTP 401 for ***, flag ***" {
		t.Fatalf("test = %+v, %v", result, err)
	}
}

// TestS15_CH_3_NotifierSeesTheChannelScope checks that a notifier learns the workspace of a workspace channel and
// none for a hub channel, so it can pick the egress policy.
func TestS15_CH_3_NotifierSeesTheChannelScope(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("hub", true, `{}`)
	envelope, err := f.keys.Seal("notification_channels", "config", "ws", []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	f.write(func(tx *db.Tx) error {
		ms := tx.Now().UnixMilli()
		if _, err := tx.ExecContext(t.Context(), `INSERT INTO workspaces (id, name, slug, created, updated)
			VALUES ('w1', 'W', 'w1', ?, ?)`, ms, ms); err != nil {
			return err
		}
		_, err := tx.ExecContext(t.Context(), `INSERT INTO notification_channels
			(id, workspace_id, name, type, config, created, updated) VALUES ('ws', 'w1', 'ws', 'telegram', ?, ?, ?)`,
			envelope, ms, ms)
		return err
	})
	var scopes []string
	s := f.sender(func(ctx context.Context, _ json.RawMessage, _ Message) error {
		id, ok := Workspace(ctx)
		if !ok {
			id = "hub"
		}
		scopes = append(scopes, id)
		return nil
	}, Network{})
	if result, err := s.TestSend(t.Context(), nil, "hub", nil); err != nil || !result.OK {
		t.Fatalf("hub test = %+v, %v", result, err)
	}
	workspace := "w1"
	if result, err := s.TestSend(t.Context(), &workspace, "ws", nil); err != nil || !result.OK {
		t.Fatalf("workspace test = %+v, %v", result, err)
	}
	if len(scopes) != 2 || scopes[0] != "hub" || scopes[1] != "w1" {
		t.Fatalf("scopes = %v, want [hub w1]", scopes)
	}
}

type pickClients struct {
	client *http.Client
	used   []string
}

func (p *pickClients) Workspace(_ context.Context, id string) (*http.Client, error) {
	p.used = append(p.used, id)
	return p.client, nil
}

func (p *pickClients) Private() *http.Client {
	p.used = append(p.used, "private")
	return p.client
}

// TestS15_CH_3_ClientOfTheScope checks that a workspace channel uses its workspace's egress client, a hub channel
// the hub's private one, and that neither follows a redirect.
func TestS15_CH_3_ClientOfTheScope(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	clients := &pickClients{client: srv.Client()}
	workspace := "w1"
	for _, ctx := range []context.Context{t.Context(), withWorkspace(t.Context(), &workspace)} {
		client, err := HTTPClient(ctx, clients)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/hook", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		err = Answer(resp, "webhook", time.Time{})
		_ = resp.Body.Close()
		if err == nil || err.Error() != "webhook: HTTP 307" {
			t.Fatalf("redirect = %v", err)
		}
	}
	if len(clients.used) != 2 || clients.used[0] != "private" || clients.used[1] != "w1" {
		t.Fatalf("clients = %v", clients.used)
	}
}
