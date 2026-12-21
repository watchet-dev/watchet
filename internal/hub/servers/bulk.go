package servers

import (
	"context"
	"encoding/json"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
)

// Mute extends a server's mute to until for a button pressed on its alert, as its own mute does (S16-TG-4).
func (s *Service) Mute(ctx context.Context, tx *db.Tx, ws, id string, until time.Time, actor string) error {
	ms := until.UnixMilli()
	return s.Bulk(ctx, tx, ws, actor, id, groups.Bulk{Action: groups.Mute, MutedUntilMS: &ms})
}

// Bulk applies a move, mute or unmute to a server as its single-item action would (S17-BLK-2, S17-BLK-3); an
// action already in effect changes nothing.
func (s *Service) Bulk(ctx context.Context, tx *db.Tx, ws, actor, id string, b groups.Bulk) error {
	item, err := readServer(ctx, tx, ws, id, nil)
	if err != nil {
		return err
	}
	if b.Action == groups.Move {
		if groups.Same(item.GroupID, b.Group) {
			return nil
		}
		if err := groups.Require(ctx, tx, ws, b.Group); err != nil {
			return err
		}
		if err := setGroup(ctx, tx, ws, id, b.Group); err != nil {
			return err
		}
		return auditServer(ctx, tx, ws, id, actor, "server.update", struct {
			Fields []string `json:"fields"`
		}{[]string{"group_id"}})
	}
	if groups.Same(item.MutedUntilMS, b.MutedUntilMS) {
		return nil
	}
	raw, err := json.Marshal(b.MutedUntilMS)
	if err != nil {
		return err
	}
	_, err = s.Patch(ctx, tx, ws, id, actor, map[string]json.RawMessage{"muted_until_ms": raw})
	return err
}
