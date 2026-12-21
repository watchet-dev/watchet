package sites

import (
	"context"
	"encoding/json"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
)

// BulkSite applies one bulk action to a site as its single-item action would (S17-BLK-3); an action already in
// effect changes nothing.
func (s *Service) BulkSite(ctx context.Context, tx *db.Tx, ws, actor, id string, b groups.Bulk) error {
	switch b.Action {
	case groups.Pause, groups.Resume:
		_, err := s.PauseSite(ctx, tx, ws, actor, id, b.Action == groups.Pause)
		return err
	case groups.Delete:
		return s.DeleteSite(ctx, tx, ws, actor, id)
	}
	site, err := readSite(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if b.Action == groups.Move {
		if groups.Same(site.GroupID, b.Group) {
			return nil
		}
		if err := groups.Require(ctx, tx, ws, b.Group); err != nil {
			return err
		}
		if err := setSiteGroup(ctx, tx, ws, id, b.Group); err != nil {
			return err
		}
		return auditConfig(ctx, tx, ws, actor, "site.update", "site", id, fieldsMeta{Fields: []string{"group_id"}})
	}
	if groups.Same(site.MutedUntilMS, b.MutedUntilMS) {
		return nil
	}
	input, err := muteInput(b.MutedUntilMS)
	if err != nil {
		return err
	}
	_, err = s.PatchSite(ctx, tx, ws, actor, id, input, HostLookup{})
	return err
}

// Mute extends the mute of a site, or of an SSL target, to until for a button pressed on its alert, as their own
// mute does (S16-TG-4). A target with linked sites follows their mutes, so each linked site's mute is extended
// instead; a longer mute stays.
func (r resolver) Mute(ctx context.Context, tx *db.Tx, ws, id string, until time.Time, actor string) error {
	ms := until.UnixMilli()
	if r.source == "site" {
		return r.service.extendSiteMute(ctx, tx, ws, actor, id, ms)
	}
	linked, err := targetSites(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if len(linked) == 0 {
		return r.service.BulkTarget(ctx, tx, ws, actor, id, groups.Bulk{Action: groups.Mute, MutedUntilMS: &ms})
	}
	for _, l := range linked {
		if err := r.service.extendSiteMute(ctx, tx, ws, actor, l.ID, ms); err != nil {
			return err
		}
	}
	return nil
}

// extendSiteMute mutes a site until ms unless its mute already lasts as long.
func (s *Service) extendSiteMute(ctx context.Context, tx *db.Tx, ws, actor, id string, ms int64) error {
	site, err := readSite(ctx, tx, ws, id)
	if err != nil || site.MutedUntilMS != nil && *site.MutedUntilMS >= ms {
		return err
	}
	return s.BulkSite(ctx, tx, ws, actor, id, groups.Bulk{Action: groups.Mute, MutedUntilMS: &ms})
}

// BulkTarget applies one bulk action to an SSL target; pause and resume switch its check off and on. An automatic
// target follows its sites: it cannot be moved, muted or deleted (S17-BLK-2).
func (s *Service) BulkTarget(ctx context.Context, tx *db.Tx, ws, actor, id string, b groups.Bulk) error {
	if b.Action == groups.Delete {
		return s.DeleteTarget(ctx, tx, ws, actor, id)
	}
	target, err := readTarget(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	var input Fields
	switch b.Action {
	case groups.Move:
		if target.AutoCreated {
			return groups.NotAllowed("an automatic certificate target follows the group of its sites")
		}
		if groups.Same(target.GroupID, b.Group) {
			return nil
		}
		if err := groups.Require(ctx, tx, ws, b.Group); err != nil {
			return err
		}
		if err := setTargetGroup(ctx, tx, ws, id, b.Group); err != nil {
			return err
		}
		return auditConfig(ctx, tx, ws, actor, "ssl.update", "ssl", id, targetPatchMeta{fieldsMeta: fieldsMeta{Fields: []string{"group_id"}}})
	case groups.Pause, groups.Resume:
		enabled := b.Action == groups.Resume
		if target.Enabled == enabled {
			return nil
		}
		input = Fields{"enabled": json.RawMessage(`false`)}
		if enabled {
			input["enabled"] = json.RawMessage(`true`)
		}
	default:
		if groups.Same(target.MutedUntilMS, b.MutedUntilMS) {
			return nil
		}
		if input, err = muteInput(b.MutedUntilMS); err != nil {
			return err
		}
	}
	_, err = s.PatchTarget(ctx, tx, ws, actor, id, input)
	return err
}

func muteInput(until *int64) (Fields, error) {
	raw, err := json.Marshal(until)
	return Fields{"muted_until_ms": raw}, err
}
