package alerting

import (
	"context"
	"errors"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// ChatActor is the audit actor of a button pressed in a chat (S16-TG-7).
const ChatActor = "telegram"

// ChatUser is whoever pressed a button in a chat: a Telegram user, not a Watchet account (S16-TG-3).
type ChatUser struct {
	Name       string // as "Ivan Petrov (@ivan)"
	TelegramID int64
}

// Outcomes of a button press (S16-TG-3, S16-TG-4, S16-TG-5).
const (
	PressDone     = "done"
	PressAlready  = "already"
	PressResolved = "resolved"
	// PressGone: the incident, its workspace or its object is gone, or the object cannot be muted.
	PressGone = "gone"
)

// PressResult is the outcome of a press; MutedUntil is the end of the object's mute after a mute press.
type PressResult struct {
	Outcome    string
	MutedUntil time.Time
}

// Muter is a SourceResolver whose objects have a mute of their own, so a button can mute them (S16-TG-4).
type Muter interface {
	// Mute extends the mute of a source's object to until as the object's own mute does, writing its audit as actor.
	Mute(ctx context.Context, tx *db.Tx, workspaceID, sourceID string, until time.Time, actor string) error
}

// Mutable reports whether the incidents of a source type can be muted with a button (S16-TG-1).
func (e *Engine) Mutable(sourceType string) bool {
	_, ok := e.sources[sourceType].(Muter)
	return ok
}

// refusedMute tells an object that is gone, or that refuses the mute (an automatic SSL target, a value out of
// range), from a failure: the press is then answered as not working instead of failing the update.
func refusedMute(err error) bool {
	var refused *httpx.Error
	return errors.Is(err, db.ErrNotFound) || errors.As(err, &refused) && refused.Status >= 400 && refused.Status < 500
}

type pressMeta struct {
	Kind       string `json:"kind"`
	By         string `json:"by"`
	TelegramID int64  `json:"telegram_user_id"`
}

type mutePressMeta struct {
	pressMeta
	SourceType   string `json:"source_type"`
	SourceID     string `json:"source_id"`
	MutedUntilMS int64  `json:"muted_until_ms"`
}

// pressed reads the incident of a press; outcome is set when the press can change nothing.
func pressed(ctx context.Context, tx *db.Tx, scope *string, id string) (pressedIncident, string, error) {
	i, err := readPressedIncident(ctx, tx, scope, id)
	if errors.Is(err, db.ErrNotFound) {
		return i, PressGone, nil
	}
	if err != nil {
		return i, "", err
	}
	if scope != nil {
		w, err := workspaces.ByID(ctx, tx, *scope)
		if errors.Is(err, db.ErrNotFound) || err == nil && w.Status != workspaces.Active {
			return i, PressGone, nil
		}
		if err != nil {
			return i, "", err
		}
	}
	if i.state == "resolved" {
		return i, PressResolved, nil
	}
	return i, "", nil
}

// AckFromChat acknowledges an open incident for a button pressed in a chat and keeps the presser's name (S16-TG-3).
func (e *Engine) AckFromChat(ctx context.Context, tx *db.Tx, scope *string, id string, by ChatUser) (PressResult, error) {
	i, outcome, err := pressed(ctx, tx, scope, id)
	if err != nil || outcome != "" {
		return PressResult{Outcome: outcome}, err
	}
	if i.acked {
		return PressResult{Outcome: PressAlready}, nil
	}
	if err := ackFromChat(ctx, tx, id, by.Name); err != nil {
		return PressResult{}, err
	}
	return PressResult{Outcome: PressDone}, access.Audit(ctx, tx, access.Entry{
		Actor: ChatActor, Action: "incident.ack", WorkspaceID: scope, TargetType: "incident", TargetID: id,
		Meta: pressMeta{Kind: i.kind, By: by.Name, TelegramID: by.TelegramID},
	})
}

// MuteFromChat mutes the object of an open incident until the given time for a button pressed in a chat; a mute
// that would end before the current one changes nothing (S16-TG-4).
func (e *Engine) MuteFromChat(ctx context.Context, tx *db.Tx, scope *string, id string, until time.Time, by ChatUser) (PressResult, error) {
	i, outcome, err := pressed(ctx, tx, scope, id)
	if err != nil || outcome != "" {
		return PressResult{Outcome: outcome}, err
	}
	resolver := e.sources[i.sourceType]
	muter, ok := resolver.(Muter)
	if !ok || scope == nil {
		return PressResult{Outcome: PressGone}, nil
	}
	current, err := resolver.MutedUntil(ctx, i.sourceID)
	if err != nil {
		return PressResult{}, err
	}
	if !current.Before(until) {
		return PressResult{Outcome: PressAlready, MutedUntil: current}, nil
	}
	if err := muter.Mute(ctx, tx, *scope, i.sourceID, until, ChatActor); refusedMute(err) {
		return PressResult{Outcome: PressGone}, nil
	} else if err != nil {
		return PressResult{}, err
	}
	return PressResult{Outcome: PressDone, MutedUntil: until}, access.Audit(ctx, tx, access.Entry{
		Actor: ChatActor, Action: "incident.mute", WorkspaceID: scope, TargetType: "incident", TargetID: id,
		Meta: mutePressMeta{
			pressMeta:  pressMeta{Kind: i.kind, By: by.Name, TelegramID: by.TelegramID},
			SourceType: i.sourceType, SourceID: i.sourceID, MutedUntilMS: until.UnixMilli(),
		},
	})
}
