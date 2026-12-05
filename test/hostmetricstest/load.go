//go:build memtest

package hostmetricstest

import (
	"context"
	"fmt"
	"time"

	"github.com/watchet-dev/watchet/internal/proto"
)

type Load struct {
	SampleEvery, SendEvery time.Duration
	Mounts, Containers     int
	PauseFrom, PauseTo     time.Time
	HistoryEnd             time.Time
}

// Run generates live samples on a regular schedule and keeps collecting through
// planned disconnects and hub restarts. Replayed samples omit Docker state.
func (a *FakeAgent) Run(ctx context.Context, load Load) error {
	defer a.Cut()
	now := a.clock.Now()
	nextSample, nextSend := now.Truncate(load.SampleEvery).Add(load.SampleEvery), now.Truncate(load.SendEvery).Add(load.SendEvery)
	var live, backlog []Sample
	var replayID string
	var replyOffset int
	ticker := a.clock.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-a.done:
			backlog = ReplaySamples(append(backlog, a.Unacked()...))
			replayID = ""
			a.Cut()
		case <-ticker.C():
			now = a.clock.Now()
			paused := !load.PauseFrom.IsZero() && !now.Before(load.PauseFrom) && now.Before(load.PauseTo)
			if paused && a.done != nil {
				a.Cut()
				backlog = append(backlog, a.Unacked()...)
				replayID = ""
			}
			for !nextSample.After(now) {
				mounts, containers := load.Mounts, load.Containers
				if a.done == nil {
					containers = 0
					backlog = append(backlog, Generate(nextSample.Unix(), mounts, containers))
				} else {
					sample := Generate(nextSample.Unix(), mounts, containers)
					live = append(live, sample)
				}
				nextSample = nextSample.Add(load.SampleEvery)
			}
			if a.done == nil {
				backlog = append(backlog, live...)
				live = nil
				if paused || a.Connect(ctx) != nil {
					continue
				}
				if !load.HistoryEnd.IsZero() && !now.Before(load.PauseTo) {
					for ts := load.HistoryEnd.Add(-time.Hour); ts.Before(load.HistoryEnd); ts = ts.Add(load.SampleEvery) {
						backlog = append(backlog, Generate(ts.Unix(), load.Mounts, 0))
					}
					load.HistoryEnd = time.Time{}
				}
				backlog = ReplaySamples(backlog)
			}
			if err := a.processReplies(&replyOffset, &replayID, &backlog); err != nil {
				return err
			}
			if !nextSend.After(now) && len(live) > 0 {
				nextSend = now.Truncate(load.SendEvery).Add(load.SendEvery)
				for i := range live[:len(live)-1] {
					live[i].Docker, live[i].Containers = nil, nil
				}
				_, err := a.sendTimed(ctx, false, live)
				live = nil
				if err != nil {
					backlog = ReplaySamples(append(backlog, a.Unacked()...))
					replayID = ""
					a.Cut()
					continue
				}
			}
			if replayID == "" && len(backlog) > 0 {
				count := min(100, len(backlog))
				var err error
				replayID, err = a.sendTimed(ctx, true, backlog[:count])
				backlog = backlog[count:]
				if err != nil {
					backlog = ReplaySamples(append(backlog, a.Unacked()...))
					replayID = ""
					a.Cut()
				}
			}
		}
	}
}

func (a *FakeAgent) sendTimed(parent context.Context, replay bool, samples []Sample) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	return a.Send(ctx, replay, samples)
}

func (a *FakeAgent) processReplies(offset *int, replayID *string, backlog *[]Sample) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, reply := range a.reply[*offset:] {
		if reply.ID == *replayID {
			*replayID = ""
		}
		switch reply.Code {
		case "":
		case proto.CodeBusy, proto.CodeInternal:
			if failed, ok := a.inflight[reply.ID]; ok {
				*backlog = ReplaySamples(append(*backlog, failed.samples...))
				delete(a.inflight, reply.ID)
			}
		default:
			return fmt.Errorf("%s received %s for metrics", a.Name, reply.Code)
		}
	}
	*offset = len(a.reply)
	return nil
}
