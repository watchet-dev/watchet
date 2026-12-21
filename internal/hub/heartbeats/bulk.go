package heartbeats

import (
	"context"
	"encoding/json"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
)

// Bulk applies one bulk action to a heartbeat as its single-item action would (S17-BLK-3); an action already in
// effect changes nothing.
func (s *Service) Bulk(ctx context.Context, tx *db.Tx, ws, actor, id string, b groups.Bulk) error {
	switch b.Action {
	case groups.Move:
		return s.SetGroup(ctx, tx, ws, actor, id, b.Group)
	case groups.Pause, groups.Resume:
		return s.SetPaused(ctx, tx, ws, actor, id, b.Action == groups.Pause)
	case groups.Delete:
		return s.Delete(ctx, tx, ws, actor, id)
	}
	h, err := readHeartbeat(ctx, tx, ws, id)
	if err != nil || groups.Same(h.MutedUntilMS, b.MutedUntilMS) {
		return err
	}
	raw, err := json.Marshal(b.MutedUntilMS)
	if err != nil {
		return err
	}
	return s.Patch(ctx, tx, ws, actor, id, Fields{"muted_until_ms": raw})
}

// SetGroup moves a heartbeat to a group, or out of any for nil, and changes nothing else.
func (s *Service) SetGroup(ctx context.Context, tx *db.Tx, ws, actor, id string, group *string) error {
	h, err := readHeartbeat(ctx, tx, ws, id)
	if err != nil || groups.Same(h.GroupID, group) {
		return err
	}
	if err := groups.Require(ctx, tx, ws, group); err != nil {
		return err
	}
	if err := setGroup(ctx, tx, ws, id, group, tx.Now().UnixMilli()); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, "heartbeat.update", h, []string{"group_id"})
}
