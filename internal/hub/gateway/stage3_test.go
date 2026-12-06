package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS3_GW_1_DeferredAnswers(t *testing.T) {
	h, _, token := hub(t, func(g *gateway.Gateway) error {
		return g.OnMessageAsync("deferred", func(_ context.Context, _ gateway.Session, m proto.Envelope, done func(error)) error {
			var mode struct{ Result string }
			if err := json.Unmarshal(m.Data, &mode); err != nil {
				return gateway.ErrBadMessage
			}
			switch mode.Result {
			case "bad":
				return gateway.ErrBadMessage
			case "handler":
				return errors.New("handler failed")
			case "busy":
				done(db.ErrBusy)
			case "disk":
				done(db.ErrDiskLow)
			case "internal":
				done(errors.New("write failed"))
			case "revoked":
				done(gateway.ErrRevoked)
			default:
				done(nil)
			}
			done(errors.New("second callback"))
			return nil
		})
	})
	a := live(t, h, token.Token)
	for _, tc := range []struct{ result, answer, code string }{
		{"ok", "ack", ""},
		{"busy", "error", "busy"},
		{"disk", "error", "busy"},
		{"internal", "error", "internal"},
		{"bad", "error", "bad_message"},
		{"handler", "error", "internal"},
	} {
		id := send(t, a, h, "deferred", nil, `{"result":"`+tc.result+`"}`)
		expectDeferred(t, a, id, tc.answer, tc.code)
	}
	send(t, a, h, "deferred", nil, `{"result":"revoked"}`)
	id := send(t, a, h, "deferred", nil, `{}`)
	expectDeferred(t, a, id, "ack", "")
}

func expectDeferred(t *testing.T, a *gatewaytest.Agent, id, typ, code string) {
	t.Helper()
	e := read(t, a)
	if e.Type != typ || e.Re == nil || *e.Re != id {
		t.Fatalf("answer = %+v, expected %s for %s", e, typ, id)
	}
	if typ == "error" {
		var body proto.Error
		if err := json.Unmarshal(e.Data, &body); err != nil || body.Code != code {
			t.Fatalf("answer error = %+v, %v, expected %s", body, err, code)
		}
	}
}

func TestS3_GW_2_DeferredSlotsAndHeartbeat(t *testing.T) {
	doneFuncs := make(chan func(error), 18)
	h, f, token := hub(t, func(g *gateway.Gateway) error {
		if err := g.OnMessageAsync("deferred", func(_ context.Context, _ gateway.Session, _ proto.Envelope, done func(error)) error {
			doneFuncs <- done
			return nil
		}); err != nil {
			return err
		}
		if g.OnMessage("deferred", func(context.Context, gateway.Session, proto.Envelope) error { return nil }) == nil {
			return errors.New("accepted two registrations")
		}
		return nil
	})
	ping := make(chan struct{}, 1)
	a := h.WireAgent(t, token.Token, gatewaytest.OnPing(func() bool {
		select {
		case ping <- struct{}{}:
		default:
		}
		return true
	}))
	if err := a.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	hello(t, a, h)
	if e := read(t, a); e.Type != "welcome" {
		t.Fatal("missing welcome")
	}
	h.Clock().Advance(19 * time.Second)
	want := make(map[string]bool)
	for range 8 {
		want[send(t, a, h, "deferred", nil, `{}`)] = true
	}
	ninth := send(t, a, h, "deferred", nil, `{}`)
	expectDeferred(t, a, ninth, "error", "busy")
	if len(doneFuncs) != 8 {
		t.Fatalf("handler ran %d times for nine uncompleted messages", len(doneFuncs))
	}
	h.Clock().Advance(8 * time.Second)
	answers := make(chan proto.Envelope, 8)
	go func() {
		for range 8 {
			e, err := a.Receive(t.Context())
			if err != nil {
				return
			}
			answers <- e
		}
	}()
	select {
	case <-ping:
	case <-time.After(2 * time.Second):
		t.Fatal("ping did not cross an eight-second deferred interval")
	}
	type awaited struct {
		wire *gatewaytest.Agent
		id   string
	}
	var other []awaited
	for range 9 {
		b := live(t, h, enrolled(t, f, "ws").Token)
		other = append(other, awaited{b, send(t, b, h, "deferred", nil, `{}`)})
	}
	eventually(t, func() bool { return len(doneFuncs) == 17 })
	for range 17 {
		(<-doneFuncs)(nil)
	}
	for range 8 {
		select {
		case e := <-answers:
			if e.Type != "ack" || e.Re == nil || !want[*e.Re] {
				t.Fatalf("unexpected answer %+v", e)
			}
			delete(want, *e.Re)
		case <-time.After(2 * time.Second):
			t.Fatal("deferred ack missing")
		}
	}
	for _, each := range other {
		expectDeferred(t, each.wire, each.id, "ack", "")
	}
}

func TestS3_GW_3_VerifyInsideExternalWrite(t *testing.T) {
	for _, tc := range []struct {
		name, sql string
		closeCode int
	}{
		{"rotated", "UPDATE servers SET token_gen=token_gen+1 WHERE id=?", proto.CloseRevoked},
		{"suspended", "UPDATE workspaces SET status='suspended' WHERE id='ws' AND EXISTS (SELECT 1 FROM servers WHERE id=?)", proto.CloseRevoked},
		{"deleted", "DELETE FROM servers WHERE id=?", proto.CloseDeleted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type deferred struct {
				s    gateway.Session
				done func(error)
			}
			pending := make(chan deferred, 1)
			h, f, token := hub(t, func(g *gateway.Gateway) error {
				return g.OnMessageAsync("deferred", func(_ context.Context, s gateway.Session, _ proto.Envelope, done func(error)) error {
					pending <- deferred{s, done}
					return nil
				})
			})
			a := live(t, h, token.Token)
			send(t, a, h, "deferred", nil, `{}`)
			job := <-pending
			h.Exec(t, tc.sql, token.ServerID)
			if err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
				return job.s.Verify(tx.Context(), tx)
			}); !errors.Is(err, gateway.ErrRevoked) {
				t.Fatalf("verify with rollback = %v", err)
			}
			id := send(t, a, h, "deferred", nil, `{}`)
			next := <-pending
			next.done(nil)
			expectDeferred(t, a, id, "ack", "")
			if err := f.a.DB.Write(t.Context(), func(tx *db.Tx) error {
				verify := job.s.Verify(tx.Context(), tx)
				if !errors.Is(verify, gateway.ErrRevoked) {
					return errors.New("expected revoked")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			job.done(gateway.ErrRevoked)
			closeCode(t, a, tc.closeCode)
		})
	}
}
