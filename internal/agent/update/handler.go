package update

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Handler runs agent.update. The first delivery stages the release and ends the process so the systemd start
// hooks apply it; the rerun after that restart only confirms the new version once it is online.
type Handler struct {
	Updater Updater
	// Recovered reports a rerun of a command the previous process left unfinished.
	Recovered  func(context.Context) bool
	WaitOnline func(context.Context) (uint64, error)
	// Systemd is true for an agent the installer set up with the update hooks and the default data dir.
	Systemd bool
	Sleep   func(context.Context, time.Duration) error
	Exit    func()
}

func (h Handler) Run(ctx context.Context, args json.RawMessage, progress func(any)) (any, error) {
	target := Target(args)
	if h.Recovered(ctx) {
		if err := h.Updater.Confirm(ctx, target, h.WaitOnline); err != nil {
			return nil, err
		}
		return map[string]string{"version": target}, nil
	}
	if h.Updater.Origin == "" {
		return nil, errors.New("agent release repository is not configured")
	}
	if !h.Systemd {
		return nil, errors.New("reinstall the systemd agent to enable updates")
	}
	if err := h.Updater.Stage(ctx, args, progress); err != nil {
		return nil, err
	}
	progress(map[string]string{"phase": "restarting"})
	// Leave the journal entry unfinished for recovery after Restart=always.
	_ = h.Sleep(ctx, 250*time.Millisecond)
	h.Exit()
	return nil, nil
}
