package hostmetrics

import (
	"reflect"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func TestS3_ROL_4_DiskMinuteMergeOrder(t *testing.T) {
	t.Parallel()
	d := storeDB(t)
	ctx := t.Context()
	a, b := serverScope{"one", "a"}, serverScope{"one", "b"}
	if err := d.Write(ctx, func(tx *db.Tx) error {
		for _, scope := range []serverScope{a, b} {
			if err := addStoreServer(tx.Context(), tx, scope); err != nil {
				return err
			}
		}
		first := diskRow{ts: 120, mount: "/", usedSum: 75, availSum: 25, totalMax: 100, pctMax: 75, inodesPctMax: ptr(8.0), n: 1}
		second := diskRow{ts: 120, mount: "/", usedSum: 50, availSum: 150, totalMax: 210, pctMax: 25, n: 1}
		for _, row := range []struct {
			scope serverScope
			ts    int64
			disk  diskRow
		}{
			{a, 121, first}, {a, 130, second}, {b, 130, second}, {b, 121, first}, {b, 121, first},
		} {
			inserted, err := putMetric(tx.Context(), tx, row.scope, raw, metricRow{ts: row.ts})
			if err != nil {
				return err
			}
			if inserted {
				if err := mergeDiskMinute(tx.Context(), tx, row.scope, row.disk); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	want := []diskRow{{ts: 120, mount: "/", usedSum: 125, availSum: 175, totalMax: 210, pctMax: 75, inodesPctMax: ptr(8.0), n: 2}}
	for _, scope := range []serverScope{a, b} {
		got, err := readDisks(ctx, d.Reader(), scope, minute, 120, 180)
		if err != nil || !reflect.DeepEqual(want, got) {
			t.Fatalf("%s disk minute = %+v, %v", scope.id, got, err)
		}
	}
}
