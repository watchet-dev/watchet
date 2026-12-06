package hostmetrics

import (
	"context"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS3_ST_2_LivenessUsesHubReceipt(t *testing.T) {
	t.Parallel()
	d := storeDB(t)
	ctx := t.Context()
	scope := serverScope{"one", "server"}
	var events []alerting.Event
	resolve := func(_ context.Context, _ *db.Tx, event alerting.Event) error {
		events = append(events, event)
		return nil
	}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		if err := addStoreServer(tx.Context(), tx, scope); err != nil {
			return err
		}
		row, err := readServer(tx.Context(), tx, scope)
		if err != nil {
			return err
		}
		if err := applyLiveness(tx, scope, row, 5000, resolve); err != nil {
			return err
		}
		row, err = readServer(tx.Context(), tx, scope)
		if err != nil {
			return err
		}
		if row.status != "online" || row.statusSinceMS == nil || *row.statusSinceMS != tx.Now().UnixMilli() ||
			row.lastSampleMS == nil || *row.lastSampleMS != 5000 {
			t.Fatalf("first receipt: %+v", row)
		}
		return applyLiveness(tx, scope, row, 3000, resolve)
	}); err != nil {
		t.Fatal(err)
	}
	row, err := readServer(ctx, d.Reader(), scope)
	if err != nil || row.lastSampleMS == nil || *row.lastSampleMS != 5000 {
		t.Fatal(row, err)
	}
	if len(events) != 1 || events[0].Kind != "server_offline" || events[0].Reason != "back online" ||
		events[0].SourceName != "Example" || events[0].URL != "/w/one/servers/server" {
		t.Fatal(events)
	}
}
