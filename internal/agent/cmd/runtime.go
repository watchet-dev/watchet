package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/conn"
	"github.com/watchet-dev/watchet/internal/agent/spool"
	"github.com/watchet-dev/watchet/internal/proto"
)

const AgentInfo = "agent.info"

// Start installs the durable sender and command handler on an agent connection.
func Start(ctx context.Context, client *conn.Client, dir string, registry *Registry) error {
	queue, err := spool.Open(dir, client.Clock)
	if err != nil {
		return err
	}
	client.Spool = queue
	started := client.Clock.Now()
	if err := registry.Register(AgentInfo, Spec{Recovery: Rerun, Run: info(client, started)}); err != nil {
		return err
	}
	runner, err := Open(ctx, dir, client.Clock, registry, client)
	if err != nil {
		return err
	}
	receive := client.Receive
	client.Receive = func(ctx context.Context, e proto.Envelope) bool {
		if receive != nil && !receive(ctx, e) {
			return false
		}
		switch e.Type {
		case "ack":
			if e.Re != nil {
				if err := queue.Ack(*e.Re); err != nil {
					slog.Warn("spool acknowledgement failed", "error", err)
				}
			}
		case "command":
			runner.Handle(e) //nolint:contextcheck // Commands outlive a connection and are canceled by the agent's context.
		}
		return true
	}
	return client.Modules.Start(ctx, sender{ctx: ctx, client: client})
}

func info(client *conn.Client, started time.Time) CommandFunc {
	return func(_ context.Context, args json.RawMessage, _ func(any)) (any, error) {
		var fields map[string]json.RawMessage
		if json.Unmarshal(args, &fields) != nil || len(fields) != 0 {
			return nil, BadArgs("agent.info takes no arguments")
		}
		count, dropped := client.Spool.Stats()
		return map[string]any{
			"agent_version": client.Hello.AgentVersion,
			"uptime_s":      int64(client.Clock.Now().Sub(started) / time.Second),
			"modules":       client.Modules.Names(), "spool_entries": count, "spool_dropped": dropped, "protocol": client.Protocol(),
		}, nil
	}
}

type sender struct {
	ctx    context.Context
	client *conn.Client
}

func (s sender) Live(typ string, data any) error {
	e, err := s.client.New(typ, nil, data)
	if err != nil {
		return err
	}
	return s.client.Send(s.ctx, e)
}

func (s sender) Request(ctx context.Context, typ string, data any) error {
	return s.client.Request(ctx, typ, data)
}

func (s sender) WaitOnline(ctx context.Context) (uint64, error) {
	return s.client.WaitOnline(ctx)
}

func (s sender) Durable(typ string, data any) error {
	if typ != "report" {
		if _, known := proto.DirectionOf(typ); known {
			return errors.New("invalid durable module message type")
		}
	}
	e, err := s.client.New(typ, nil, data)
	if err != nil {
		return err
	}
	return s.client.Durable(s.ctx, e)
}
