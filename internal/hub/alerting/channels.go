package alerting

import (
	"context"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// ChannelFailed records that a channel gave up on a message and tells one other channel (S1-OUT-10).
func (e *Engine) ChannelFailed(ctx context.Context, tx *db.Tx, workspaceID *string, channelID, reason string) error {
	event, err := channelEvent(ctx, tx, workspaceID, channelID)
	if err != nil || event.SourceName == "" {
		return err
	}
	event.Reason = reason
	return e.Open(ctx, tx, event)
}

// ChannelWorks closes the incident of a channel that delivered a message again.
func (e *Engine) ChannelWorks(ctx context.Context, tx *db.Tx, workspaceID *string, channelID string) error {
	event, err := channelEvent(ctx, tx, workspaceID, channelID)
	if err != nil || event.SourceName == "" {
		return err
	}
	event.Reason = "message delivered"
	return e.Resolve(ctx, tx, event)
}

// ChannelClosed closes the incident of a channel that was deleted, turned off or set up anew.
func (e *Engine) ChannelClosed(ctx context.Context, tx *db.Tx, workspaceID *string, channelID, reason string) error {
	sourceType := "channel"
	if workspaceID == nil {
		sourceType = "hub"
	}
	return e.ResolveAll(ctx, tx, sourceType, channelID, reason)
}

func channelEvent(ctx context.Context, tx *db.Tx, workspaceID *string, channelID string) (Event, error) {
	name, err := channelName(ctx, tx, workspaceID, channelID)
	if err != nil || name == "" {
		return Event{}, err
	}
	event := Event{
		SourceType: "hub", SourceID: channelID, SourceName: name, Kind: "hub_channel_failing", Severity: Critical,
		URL: "/admin/alerts",
	}
	if workspaceID != nil {
		w, err := workspaces.ByID(ctx, tx, *workspaceID)
		if err != nil {
			return Event{}, err
		}
		event.WorkspaceID, event.SourceType, event.Kind = w.ID, "channel", "channel_failing"
		event.URL = "/w/" + w.Slug + "/notifications"
	}
	return event, nil
}

// relay picks the one channel that tells about a failing one: a working channel of the usual route, else any other.
// More than one would repeat the same news.
func relay(all, routed []channel, failing string) []channel {
	for _, c := range slices.Concat(routed, all) {
		if c.ID != failing && !c.Failed {
			return []channel{c}
		}
	}
	return nil
}
