package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/docker"
	"github.com/watchet-dev/watchet/internal/agent/module"
	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

const (
	maxSamples  = 100
	maxEnvelope = 256 << 10
)

// Reserve envelope overhead with the longest possible timestamp and a full ULID.
var envelopeOverhead = func() int {
	raw, err := proto.Encode(proto.Envelope{
		V: proto.Current, Type: "metrics", ID: "00000000000000000000000000",
		TS: math.MinInt64, Data: json.RawMessage("{}"),
	})
	if err != nil {
		panic(err)
	}
	return len(raw) - len("{}")
}()

type wireSample struct {
	Sample
	Docker     *docker.Observation `json:"docker,omitempty"`
	Containers *[]docker.Container `json:"containers,omitempty"`
}

type message struct {
	data       json.RawMessage
	samples    map[int64]struct{}
	replay     bool
	cancel     context.CancelFunc
	retryAt    time.Time
	onSendTick bool
}

type result struct {
	msg *message
	err error
	at  time.Time
}

func (s *sampler) build(replay bool) *message {
	msg := &message{replay: replay, samples: make(map[int64]struct{})}
	if replay {
		msg.data = append(msg.data, `{"replay":true,"samples":[`...)
	} else {
		msg.data = append(msg.data, `{"replay":false,"samples":[`...)
	}
	emptyLen := len(msg.data)
	if !replay {
		// Keep the newest samples that fit by count and size, so the live message always ends with the
		// newest sample and its Docker observation. Older ones become backlog (S3-AGM-5, S3-AGM-7).
		remaining, size := maxSamples, emptyLen+len("]}")+envelopeOverhead
		for i := s.ring.size - 1; i >= 0; i-- {
			item := s.ring.at(i)
			if item.seq != s.seq {
				continue
			}
			if remaining > 0 {
				raw, err := json.Marshal(s.wire(item, false))
				if err != nil || emptyLen+len(raw)+len("]}")+envelopeOverhead > maxEnvelope {
					continue // dropped by the loop below
				}
				if size+len(raw)+1 <= maxEnvelope {
					size += len(raw) + 1
					remaining--
					continue
				}
				remaining = 0
			}
			item.seq = 0
		}
	}
	var dropped map[int64]struct{}
	for i := range s.ring.size {
		if len(msg.samples) == maxSamples {
			break
		}
		item := s.ring.at(i)
		if replay == (s.seq != 0 && item.seq == s.seq) {
			continue
		}
		value := s.wire(item, replay)
		raw, err := json.Marshal(value)
		if err != nil || emptyLen+len(raw)+len("]}")+envelopeOverhead > maxEnvelope {
			if dropped == nil {
				dropped = make(map[int64]struct{})
			}
			dropped[value.TS] = struct{}{}
			s.opts.Log.Warn("metrics sample could not fit in a message", "ts", value.TS)
			continue
		}
		size := len(msg.data) + len(raw) + len("]}") + envelopeOverhead
		if len(msg.samples) > 0 {
			size++
		}
		if size > maxEnvelope {
			break
		}
		if len(msg.samples) > 0 {
			msg.data = append(msg.data, ',')
		}
		msg.data = append(msg.data, raw...)
		msg.samples[value.TS] = struct{}{}
	}
	if len(dropped) > 0 {
		s.ring.remove(dropped)
	}
	if len(msg.samples) == 0 {
		return nil
	}
	msg.data = append(msg.data, ']', '}')
	return msg
}

// wire adds the newest Docker observation to the live copy of the newest sample.
func (s *sampler) wire(item *queuedSample, replay bool) wireSample {
	if !replay && item.sample.TS == s.observation.TS {
		return s.observation
	}
	return wireSample{Sample: item.sample}
}

func (s *sampler) sendWhenDue(ctx context.Context, msg *message, now, sendAt time.Time) {
	if msg == nil || msg.cancel != nil || msg.retryAt.After(now) {
		return
	}
	if msg.onSendTick && !sendAt.After(msg.retryAt) {
		return
	}
	requestCtx, cancel := clock.WithTimeout(module.ForSession(ctx, s.seq), s.opts.Clock, 30*time.Second)
	msg.cancel = cancel
	go func() {
		defer cancel()
		err := s.sender.Request(requestCtx, "metrics", msg.data)
		select {
		case s.results <- result{msg: msg, err: err, at: s.opts.Clock.Now()}:
		case <-ctx.Done():
		}
	}()
}

func (s *sampler) handleAnswer(answer result) {
	msg := answer.msg
	current := &s.live
	if msg.replay {
		current = &s.replay
	}
	if *current != msg {
		// A message of an ended session: the hub stored an acked one, so its samples
		// leave the backlog; retry and first-ack state stay with the current session.
		if answer.err == nil {
			s.ring.remove(msg.samples)
		}
		return
	}
	msg.cancel()
	msg.cancel = nil
	msg.onSendTick = false
	var reply *module.HubError
	errors.As(answer.err, &reply)
	switch {
	case answer.err == nil:
		s.ring.remove(msg.samples)
		*current = nil
		if !msg.replay && !s.firstAck {
			s.firstAck = true
			s.opts.Log.Info("first metrics ack", "session", s.seq)
		}
	case errors.Is(answer.err, module.ErrOffline):
		if msg.replay {
			s.replayPaused = true
		} else {
			for i := range s.ring.size {
				item := s.ring.at(i)
				if _, ok := msg.samples[item.sample.TS]; ok {
					item.seq = 0
				}
			}
		}
		*current = nil
	case reply != nil && reply.Code == proto.CodeBadMessage:
		s.ring.remove(msg.samples)
		*current = nil
		s.opts.Log.Warn("hub rejected metrics message", "replay", msg.replay)
	case msg.replay:
		msg.retryAt = answer.at.Add(10 * time.Second)
	case reply != nil && reply.Code == proto.CodeBusy:
		msg.retryAt = answer.at.Add(5 * time.Second)
	default:
		msg.retryAt = answer.at
		msg.onSendTick = true
	}
}
