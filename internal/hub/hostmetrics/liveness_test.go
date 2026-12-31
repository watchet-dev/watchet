package hostmetrics

import (
	"context"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS3_ST_2_LivenessUsesHubReceipt(t *testing.T) {
	t.Parallel()
	d, _, _, c := fixtureIngest(t, false)
	ctx := t.Context()
	received := c.Now().Add(-time.Second).UnixMilli()
	scope := serverScope{"one", "server"}
	var events []alerting.Event
	resolve := func(_ context.Context, _ *db.Tx, event alerting.Event) error {
		events = append(events, event)
		return nil
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		row, err := readServer(tx.Context(), tx, scope)
		if err != nil {
			return err
		}
		if err := applyLiveness(tx, scope, row, received, resolve); err != nil {
			return err
		}
		row, err = readServer(tx.Context(), tx, scope)
		if err != nil {
			return err
		}
		if row.status != "online" || row.statusSinceMS == nil || *row.statusSinceMS != tx.Now().UnixMilli() ||
			row.lastSampleMS == nil || *row.lastSampleMS != received {
			t.Fatalf("first receipt: %+v", row)
		}
		return applyLiveness(tx, scope, row, received-2000, resolve)
	}); err != nil {
		t.Fatal(err)
	}
	row, err := readServer(ctx, d.Reader(), scope)
	if err != nil || row.lastSampleMS == nil || *row.lastSampleMS != received {
		t.Fatal(row, err)
	}
	if len(events) != 1 || events[0].Kind != "server_offline" || events[0].Reason != "back online" ||
		events[0].SourceName != "Example" || events[0].URL != "/w/one/servers/server" {
		t.Fatal(events)
	}
}
