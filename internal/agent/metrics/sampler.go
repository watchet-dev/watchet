package metrics

import (
	"context"
	"time"

	"github.com/watchet-dev/watchet/internal/agent/module"
)

type sampler struct {
	opts   Options
	cfg    Config
	sender module.Sender
	ring   ring

	seq          uint64
	firstSent    bool
	firstAck     bool
	replayPaused bool
	live         *message
	replay       *message
	results      chan result

	nextSample time.Time
	nextSend   time.Time
	lastSample int64
	lastDisk   int64
	dropped    int
	lastWarn   time.Time

	observation wireSample
}

func newSampler(opts Options, cfg Config, sender module.Sender) *sampler {
	now := opts.Clock.Now()
	cfg = cfg.effective()
	s := &sampler{
		opts: opts, cfg: cfg, sender: sender, results: make(chan result, 2),
		nextSample: now.Add(time.Second),
		nextSend:   nextBoundary(now, cfg.SendInterval),
	}
	s.ring.resize(bufferCapacity(opts.Buffer, cfg.SampleInterval))
	return s
}

func nextBoundary(t time.Time, interval int) time.Time {
	second := t.Unix()
	step := int64(interval)
	return time.Unix(second-second%step+step, 0)
}

func (s *sampler) run(ctx context.Context, config func() Config) {
	now := s.opts.Clock.Now()
	s.opts.Source.Read(ctx, now.Unix(), false, Filters{Mounts: s.cfg.Mounts, NICs: s.cfg.NICs})
	timer := s.opts.Clock.NewTimer(s.nextSample.Sub(s.opts.Clock.Now()))
	defer timer.Stop()
	defer s.resetSession(0)
	for {
		select {
		case <-ctx.Done():
			return
		case answer := <-s.results:
			s.syncSession(ctx)
			s.handleAnswer(answer)
		case <-timer.C():
		}
		if ctx.Err() != nil {
			return
		}
		s.syncSession(ctx)
		s.onTimer(ctx, config)
		timer.Reset(s.nextWake().Sub(s.opts.Clock.Now()))
	}
}

func (s *sampler) nextWake() time.Time {
	next := s.nextSample
	if s.nextSend.Before(next) {
		next = s.nextSend
	}
	for _, msg := range []*message{s.live, s.replay} {
		if msg != nil && msg.cancel == nil && !msg.onSendTick && !msg.retryAt.IsZero() && msg.retryAt.Before(next) {
			next = msg.retryAt
		}
	}
	return next
}

func (s *sampler) onTimer(ctx context.Context, config func() Config) {
	now := s.opts.Clock.Now()
	s.followStepBack(now)
	if !s.nextSample.After(now) {
		ts := s.nextSample.Unix()
		onTime := now.Sub(s.nextSample) <= time.Duration(s.cfg.SampleInterval)*time.Second
		if onTime && ts > s.lastSample {
			next := config()
			if next.SendInterval != s.cfg.SendInterval {
				s.nextSend = nextBoundary(time.Unix(ts-1, 0), next.SendInterval)
			}
			s.cfg = next
			s.noteDrops(s.ring.resize(bufferCapacity(s.opts.Buffer, next.SampleInterval)))
			s.takeSample(ctx, ts)
		}
		s.nextSample = nextBoundary(s.opts.Clock.Now(), s.cfg.SampleInterval)
	}
	now = s.opts.Clock.Now()
	var sendAt time.Time
	if !s.nextSend.After(now) {
		sendAt = s.nextSend
		s.nextSend = nextBoundary(now, s.cfg.SendInterval)
	}
	if s.seq == 0 {
		return
	}
	if s.live == nil && (!sendAt.IsZero() || !s.firstSent) {
		s.live = s.build(false)
		if s.live != nil {
			s.firstSent = true
		}
	}
	s.sendWhenDue(ctx, s.live, now, sendAt)
	if s.firstAck && !s.replayPaused {
		if s.replay == nil {
			s.replay = s.build(true)
		}
		s.sendWhenDue(ctx, s.replay, now, time.Time{})
	}
}

// followStepBack restarts the schedule at the new clock when the wall clock stepped back (S3-AGM-2). A tick is
// never more than one interval ahead otherwise; without this the timer sleeps until the clock catches up, and the
// hub marks the server offline meanwhile.
func (s *sampler) followStepBack(now time.Time) {
	if s.nextSample.Sub(now) <= time.Duration(s.cfg.SampleInterval)*time.Second &&
		s.nextSend.Sub(now) <= time.Duration(s.cfg.SendInterval)*time.Second {
		return
	}
	scheduled := s.nextSample
	s.nextSample = nextBoundary(now, s.cfg.SampleInterval)
	s.nextSend = nextBoundary(now, s.cfg.SendInterval)
	// Samples stamped before the step at or after the next tick would break the ascending order the hub requires
	// in a message.
	stale := make(map[int64]struct{})
	for i := range s.ring.size {
		if ts := s.ring.at(i).sample.TS; ts >= s.nextSample.Unix() {
			stale[ts] = struct{}{}
		}
	}
	s.ring.remove(stale)
	s.lastSample, s.lastDisk = 0, 0
	// Built messages may hold stale samples and a retry time on the old clock: drop them and build again from the
	// ring. A late ack of one then retires only its samples that are still valid.
	for _, msg := range []*message{s.live, s.replay} {
		if msg == nil {
			continue
		}
		for ts := range stale {
			delete(msg.samples, ts)
		}
		if msg.cancel != nil {
			msg.cancel()
		}
	}
	s.live, s.replay = nil, nil
	s.opts.Log.Warn("system clock stepped back, metrics schedule restarted",
		"scheduled", scheduled, "now", now, "dropped", len(stale))
}

func (s *sampler) syncSession(ctx context.Context) {
	// WaitOnline returns a ready session before waiting on the context.
	probe, cancel := context.WithCancel(ctx)
	cancel()
	seq, _ := s.sender.WaitOnline(probe)
	if seq != s.seq {
		s.resetSession(seq)
	}
}

func (s *sampler) resetSession(seq uint64) {
	for _, msg := range []*message{s.live, s.replay} {
		if msg != nil && msg.cancel != nil {
			msg.cancel()
		}
	}
	s.live, s.replay = nil, nil
	s.seq = seq
	s.firstSent, s.firstAck, s.replayPaused = false, false, false
}

func (s *sampler) takeSample(ctx context.Context, ts int64) {
	diskInterval := int64(s.cfg.DiskInterval)
	disks := s.lastDisk == 0 || ts/diskInterval > s.lastDisk/diskInterval
	if disks {
		s.lastDisk = ts
	}
	sample := s.opts.Source.Read(ctx, ts, disks, Filters{Mounts: s.cfg.Mounts, NICs: s.cfg.NICs})
	s.observation = wireSample{Sample: sample}
	if s.cfg.Docker && s.opts.Docker != nil {
		info, containers := s.opts.Docker.Read(ctx, s.opts.Cores)
		s.observation.Docker = &info
		if info.State == "ok" {
			s.observation.Containers = &containers
		}
	}
	s.lastSample = ts
	if s.ring.push(queuedSample{sample: sample, seq: s.seq}) {
		s.noteDrops(1)
	}
	s.opts.Log.Debug("metrics sample", "sample", s.observation)
}

func (s *sampler) noteDrops(n int) {
	if n == 0 {
		return
	}
	s.dropped += n
	now := s.opts.Clock.Now()
	if s.lastWarn.IsZero() || now.Sub(s.lastWarn) >= time.Hour {
		s.opts.Log.Warn("metrics ring dropped oldest samples", "dropped", s.dropped)
		s.lastWarn = now
	}
}
