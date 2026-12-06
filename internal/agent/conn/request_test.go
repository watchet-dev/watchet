package conn

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS3_AMD_1_S3_AMD_2_RequestAndWaitOnline(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	client := &Client{Clock: clock.Real(), Hello: Hello("dev", "demo", "linux", "arm64", 1), Modules: &module.Registry{}}
	sent := make(chan string, 10)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = ws.CloseNow() }()
		s := &Session{socket: ws, protocol: 1}
		hello, err := read(ctx, s)
		if err != nil {
			return
		}
		welcome, err := client.New("welcome", &hello.ID, proto.Welcome{Protocol: 1, Config: json.RawMessage("{}")})
		if err != nil {
			t.Error(err)
			return
		}
		if err := s.Send(ctx, welcome); err != nil {
			t.Error(err)
			return
		}
		for {
			message, err := read(ctx, s)
			if err != nil || message.Type == "drop" {
				return
			}
			sent <- message.ID
			var answer proto.Envelope
			switch message.Type {
			case "reject":
				answer, err = client.New("error", &message.ID, proto.Error{Code: "busy"})
			case "silent":
				continue
			default:
				answer, err = client.New("ack", &message.ID, proto.Ack{})
			}
			if err != nil {
				t.Error(err)
				return
			}
			if err := s.Send(ctx, answer); err != nil {
				t.Error(err)
				return
			}
		}
	}))
	defer hub.Close()
	client.Socket = "ws" + strings.TrimPrefix(hub.URL, "http")
	if err := client.Request(ctx, "measure", struct{}{}); !errors.Is(err, module.ErrOffline) {
		t.Fatalf("offline request = %v", err)
	}
	waitCtx, waitCancel := context.WithCancel(ctx)
	waitCancel()
	if _, err := client.WaitOnline(waitCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("offline waiter = %v", err)
	}
	for seq := uint64(1); seq <= 2; seq++ {
		done := make(chan error, 1)
		go func() { done <- client.Connect(ctx) }()
		if got, err := client.WaitOnline(ctx); err != nil || got != seq {
			t.Fatalf("ready sequence = %d, %v, want %d", got, err, seq)
		}
		if got, err := client.WaitOnline(ctx); err != nil || got != seq {
			t.Fatalf("already ready sequence = %d, %v, want %d", got, err, seq)
		}
		if err := client.Request(ctx, "measure", struct{}{}); err != nil {
			t.Fatalf("ack = %v", err)
		}
		err := client.Request(ctx, "reject", struct{}{})
		var rejection *module.HubError
		if !errors.As(err, &rejection) || rejection.Code != "busy" {
			t.Fatalf("hub error = %v", err)
		}
		if first, second := <-sent, <-sent; first == second {
			t.Fatal("requests reused an envelope ID")
		}
		if err := client.Request(ctx, "measure", map[string]string{"value": strings.Repeat("x", proto.MaxMessage)}); !errors.Is(err, proto.ErrTooLarge) {
			t.Fatalf("oversize = %v", err)
		}
		if len(sent) != 0 {
			t.Fatal("oversize frame was sent")
		}
		waitCtx, waitCancel := context.WithCancel(ctx)
		noAnswer := make(chan error, 1)
		go func() { noAnswer <- client.Request(waitCtx, "silent", struct{}{}) }()
		<-sent
		waitCancel()
		if err := <-noAnswer; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled request = %v", err)
		}
		if err := client.Request(ctx, "drop", struct{}{}); !errors.Is(err, module.ErrOffline) {
			t.Fatalf("dropped request = %v", err)
		}
		if err := <-done; err == nil {
			t.Fatal("closed connection returned no error")
		}
	}
}
