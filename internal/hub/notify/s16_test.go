package notify

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// refNotifier reports the ID a service gave the sent message.
type refNotifier struct{ ref string }

func (refNotifier) Kind() string { return "telegram" }

func (refNotifier) Send(context.Context, json.RawMessage, Message) error {
	return errors.New("the sender must use SendRef")
}

func (n refNotifier) SendRef(context.Context, json.RawMessage, Message) (string, error) {
	return n.ref, nil
}

// TestS16_TG_1_SentMessageIDIsKept checks that the ID a notifier reports is kept with the sent delivery, and that a
// delivery not sent yet cannot be read as sent.
func TestS16_TG_1_SentMessageIDIsKept(t *testing.T) {
	t.Parallel()
	f := setup(t)
	incident := "inc"
	f.incident(incident)
	f.channel("a", true, `{}`)
	f.queue("out", &incident, "a", "opened", 0)
	f.queue("later", nil, "a", "summary", time.Hour)
	s := New(f.db, f.keys, f.clock, nil, Network{})
	if err := s.Register(refNotifier{"4242"}); err != nil {
		t.Fatal(err)
	}
	s.Freeze()
	s.pass(t.Context())
	sent, err := SentByID(t.Context(), f.db.Reader(), "out")
	if err != nil || sent.Ref != "4242" || sent.IncidentID == nil || *sent.IncidentID != incident ||
		sent.ChannelID == nil || *sent.ChannelID != "a" || sent.WorkspaceID != nil {
		t.Fatalf("sent = %+v, %v", sent, err)
	}
	if _, err := SentByID(t.Context(), f.db.Reader(), "later"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("pending delivery = %v", err)
	}
}
