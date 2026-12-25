package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

// workspaceChannel adds a channel with one waiting message to a workspace, which it creates when needed.
func (f fixture) workspaceChannel(workspace, id string) {
	f.t.Helper()
	envelope, err := f.keys.Seal("notification_channels", "config", id, []byte(`{}`))
	if err != nil {
		f.t.Fatal(err)
	}
	body, err := json.Marshal(Message{Event: "opened", Title: id})
	if err != nil {
		f.t.Fatal(err)
	}
	f.write(func(tx *db.Tx) error {
		ms := tx.Now().UnixMilli()
		if _, err := tx.ExecContext(f.t.Context(), `INSERT INTO workspaces (id, name, slug, created, updated)
			VALUES (?1, ?1, ?1, 0, 0) ON CONFLICT (id) DO NOTHING`, workspace); err != nil {
			return err
		}
		if _, err := tx.ExecContext(f.t.Context(), `INSERT INTO notification_channels
			(id, workspace_id, name, type, config, created, updated) VALUES (?1, ?2, ?1, 'telegram', ?3, 0, 0)`,
			id, workspace, envelope); err != nil {
			return err
		}
		_, err := tx.ExecContext(f.t.Context(), `INSERT INTO notifications_log
			(id, workspace_id, channel_id, event, state, next_attempt_ms, title, body, created, updated)
			VALUES (?1, ?2, ?1, 'opened', 'pending', ?3, ?1, ?4, ?3, ?3)`, id, workspace, ms, string(body))
		return err
	})
}

// The outbox is read every second: its plan must not depend on statistics, which a new hub does not have.
func TestS1_OUT_1_DueReadsOnlyTheIncidentsHistory(t *testing.T) {
	t.Parallel()
	f := setup(t)
	rows, err := f.db.Reader().QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+dueQuery, 0, "[]", "[]")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if got := plan.String(); !strings.Contains(got, "notifications_log_incident") || strings.Contains(got, "notifications_log_workspace") {
		t.Fatalf("plan of the outbox query:\n%s", got)
	}
}

// TestS1_OUT_1_OneWorkspaceCannotHoldTheSends: receivers of one workspace that never answer take two sends at most,
// so the alerts of other workspaces and of the hub go out meanwhile.
func TestS1_OUT_1_OneWorkspaceCannotHoldTheSends(t *testing.T) {
	t.Parallel()
	f := setup(t)
	for i := range 10 {
		f.workspaceChannel("team-a", fmt.Sprintf("hang-%d", i))
	}
	f.workspaceChannel("team-b", "team-b")
	f.channel("hub", true, `{}`)
	f.queue("hub", nil, "hub", "opened", 0)
	entered := make(chan string, 12)
	release := make(chan struct{})
	s := f.sender(func(_ context.Context, _ json.RawMessage, m Message) error {
		entered <- m.Title
		if strings.HasPrefix(m.Title, "hang") {
			<-release
		}
		return nil
	}, Network{})
	defer func() {
		close(release)
		s.inflight.Wait()
	}()
	s.dispatch(t.Context())
	hanging, others := 0, map[string]bool{}
	for hanging < 2 || len(others) < 2 {
		select {
		case title := <-entered:
			if strings.HasPrefix(title, "hang") {
				hanging++
			} else {
				others[title] = true
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%d hanging sends, others sent: %v", hanging, others)
		}
	}
	select {
	case title := <-entered:
		t.Fatalf("a third send of one workspace: %s", title)
	case <-time.After(200 * time.Millisecond):
	}
}

// TestS1_ENG_18_DirectSendTakesNoSlot: the hub's last-resort alert does not wait behind other sends.
func TestS1_ENG_18_DirectSendTakesNoSlot(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("hub", true, `{}`)
	s := f.sender(func(context.Context, json.RawMessage, Message) error { return nil }, Network{})
	defer fillSlots(s)()
	done := make(chan error, 1)
	go func() { done <- s.SendDirect(t.Context(), "hub", Message{Event: "opened", Title: "hub"}) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the direct send waited for a slot")
	}
}

// TestS1_OUT_6_OneObjectLeavesRoomForOthers: one object that keeps opening and resolving gets half of a channel's
// messages a minute, so an alert about another object still arrives on its own.
func TestS1_OUT_6_OneObjectLeavesRoomForOthers(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	queue := func(id, source string) {
		f.queue(id, nil, "a", "opened", 0)
		body, err := json.Marshal(Message{Event: "opened", Title: id, Source: &alerting.MessageSource{Type: "heartbeat", ID: source}})
		if err != nil {
			t.Fatal(err)
		}
		f.write(func(tx *db.Tx) error {
			_, err := tx.ExecContext(t.Context(), "UPDATE notifications_log SET body = ? WHERE id = ?", string(body), id)
			return err
		})
	}
	for i := range 25 {
		queue(fmt.Sprintf("flap %02d", i), "flapping")
	}
	queue("quiet", "quiet")
	var sent []string
	s := f.sender(func(_ context.Context, _ json.RawMessage, m Message) error {
		sent = append(sent, m.Title)
		return nil
	}, Network{})
	s.pass(t.Context())
	if len(sent) != 11 || sent[9] != "flap 09" || sent[10] != "quiet" {
		t.Fatalf("sent %v", sent)
	}
	if r := f.status("flap 10"); r.state != "skipped" || r.detail != "collapsed" {
		t.Fatalf("over the object's share: %+v", r)
	}
	f.clock.Advance(time.Minute)
	s.pass(t.Context())
	if len(sent) != 12 || sent[11] != "More alerts" {
		t.Fatalf("a minute later: %v", sent[11:])
	}
}

// lockLog makes every change of a delivery row fail, as a full disk does; the returned function lifts it.
func (f fixture) lockLog() func() {
	exec := func(statement string) {
		f.t.Helper()
		f.write(func(tx *db.Tx) error {
			_, err := tx.ExecContext(f.t.Context(), statement)
			return err
		})
	}
	exec(`CREATE TRIGGER locked BEFORE UPDATE ON notifications_log BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	return func() { exec("DROP TRIGGER locked") }
}

// TestS1_OUT_4_UnrecordedResultIsNotSentAgain: while the result of an attempt cannot be written, only the write is
// tried again, never the send.
func TestS1_OUT_4_UnrecordedResultIsNotSentAgain(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("good", true, `{}`)
	f.channel("bad", true, `{}`)
	f.queue("good", nil, "good", "opened", 0)
	f.queue("bad", nil, "bad", "opened", 0)
	var mu sync.Mutex
	sends := map[string]int{}
	s := f.sender(func(_ context.Context, _ json.RawMessage, m Message) error {
		mu.Lock()
		defer mu.Unlock()
		sends[m.Title]++
		if m.Title == "bad" {
			return errors.New("refused")
		}
		return nil
	}, Network{})
	unlock := f.lockLog()
	sentAt := f.clock.Now()
	for range 90 {
		s.pass(t.Context())
		f.clock.Advance(time.Second)
	}
	if sends["good"] != 1 || sends["bad"] != 1 {
		t.Fatalf("sends while nothing can be written = %v", sends)
	}
	unlock()
	f.clock.Advance(time.Minute)
	s.pass(t.Context())
	if r := f.status("good"); r.state != "sent" || r.attempts != 1 {
		t.Fatalf("the sent row = %+v", r)
	}
	var sentMS int64
	if err := f.db.Reader().QueryRowContext(t.Context(), "SELECT sent_ms FROM notifications_log WHERE id = 'good'").Scan(&sentMS); err != nil ||
		sentMS != sentAt.UnixMilli() {
		t.Fatalf("sent_ms = %d, %v, want the time of the send %d", sentMS, err, sentAt.UnixMilli())
	}
	if r := f.status("bad"); r.state != "pending" || r.attempts != 1 || r.detail != "refused" {
		t.Fatalf("the failed row = %+v", r)
	}
	// The failed row goes on with its ordinary retries.
	f.clock.Advance(10 * time.Second)
	s.pass(t.Context())
	if sends["good"] != 1 || sends["bad"] != 2 {
		t.Fatalf("sends after the writes work again = %v", sends)
	}
}

// TestS1_OUT_4_UnrecordedResultYieldsToASkip: a resolve that supersedes the row first keeps its word.
func TestS1_OUT_4_UnrecordedResultYieldsToASkip(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.channel("a", true, `{}`)
	f.queue("row", nil, "a", "opened", 0)
	sends := 0
	s := f.sender(func(context.Context, json.RawMessage, Message) error { sends++; return nil }, Network{})
	unlock := f.lockLog()
	s.pass(t.Context())
	unlock()
	f.write(func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), `UPDATE notifications_log SET state = 'skipped', error = 'superseded',
			next_attempt_ms = NULL WHERE id = 'row'`)
		return err
	})
	for range 2 {
		f.clock.Advance(time.Minute)
		s.pass(t.Context())
	}
	if r := f.status("row"); sends != 1 || r.state != "skipped" || r.detail != "superseded" {
		t.Fatalf("%d sends, row %+v", sends, r)
	}
}
