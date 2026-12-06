//go:build itest

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
	"github.com/watchet-dev/watchet/internal/proto"
)

func TestS3_WIRE_1_SIGTERMFlushesQueuedMetrics(t *testing.T) {
	a := startAgentHub(t, "watchet-alerttest")
	issue, _ := a.create()
	enrolled, _ := a.enroll(issue.Code)
	wire := gatewaytest.New(t, a.hub.Client(), a.hub.Origin, enrolled.Token)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := wire.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	c := clock.Real()
	send := func(version int, name, body string) string {
		t.Helper()
		id := db.NewID(c)
		err := wire.Send(ctx, proto.Envelope{V: version, ID: id, Type: name, TS: c.Now().Unix(), Data: json.RawMessage(body)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	send(1, "hello", `{"agent_version":"1.2.3","protocol":{"min":1,"max":2},"host":{"hostname":"shutdown"},"capabilities":["metrics"]}`)
	welcome, err := wire.Receive(ctx)
	if err != nil || welcome.Type != "welcome" {
		t.Fatal(welcome.Type, err)
	}
	ts := c.Now().Unix()
	send(welcome.V, "metrics", fmt.Sprintf(`{"replay":false,"samples":[{"ts":%d,"cpu":42}]}`, ts))
	// An immediate error for the next message proves the gateway read the
	// preceding metrics frame without waiting for its write.
	barrier := send(welcome.V, "metrics", `{"replay":false,"samples":[]}`)
	reply, err := wire.Receive(ctx)
	if err != nil || reply.Type != "error" || reply.Re == nil || *reply.Re != barrier {
		t.Fatal(reply, err)
	}
	assertCount := func(want int) {
		t.Helper()
		dbQuery(t, a.hub.Dir, func(ctx context.Context, q db.Querier) error {
			var count int
			if err := q.QueryRowContext(ctx, "SELECT count(*) FROM metrics_raw WHERE server_id=? AND ts=?", enrolled.ServerID, ts).Scan(&count); err != nil {
				return err
			}
			if count != want {
				return fmt.Errorf("found %d samples, want %d", count, want)
			}
			return nil
		})
	}
	assertCount(0)
	a.hub.Stop()
	assertCount(1)
}
