package sites

import (
	"context"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/schedule"
)

func TestS16_TG_4_MuteFromAnAlert(t *testing.T) {
	t.Parallel()
	s, _, _ := domainService(t)
	ctx := t.Context()
	now := time.Unix(3600, 0) // the database's clock: site and target patches check a mute's end against it
	c := clock.NewFake(now)
	s.clock = c
	s.scopes = make(map[schedule.Key]checkScope)
	s.scheduler = schedule.New(c, 1, func(context.Context, schedule.Key, schedule.Trigger) (any, error) { return nil, nil },
		func(int64) int64 { return 0 })
	s.scheduler.Start(ctx)
	t.Cleanup(func() {
		if err := s.scheduler.Stop(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	far := now.Add(48 * time.Hour).UnixMilli()
	seedTargets(t, s, "one", SSLTarget{ID: "linked", Host: "example.test", Enabled: true},
		SSLTarget{ID: "solo", Host: "solo.example.test", Enabled: true})
	if err := s.db.Write(ctx, func(tx *db.Tx) error {
		long := testSite("long")
		long.MutedUntilMS = &far
		for _, site := range []Site{long, testSite("short"), testSite("plain")} {
			if err := insertSite(ctx, tx, "one", site); err != nil {
				return err
			}
		}
		for _, id := range []string{"long", "short"} {
			if err := insertLink(ctx, tx, "one", "linked", id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	until := now.Add(8 * time.Hour)
	mute := func(source, id string) {
		t.Helper()
		r := resolver{service: s, source: source}
		if err := s.db.Write(ctx, func(tx *db.Tx) error { return r.Mute(ctx, tx, "one", id, until, "telegram") }); err != nil {
			t.Fatalf("mute %s %s: %v", source, id, err)
		}
	}
	mute("site", "plain")
	mute("site", "long")
	mute("ssl", "linked")
	mute("ssl", "solo")
	q := s.db.Reader()
	want := map[string]int64{"plain": until.UnixMilli(), "short": until.UnixMilli(), "long": far}
	for id, ms := range want {
		site, err := readSite(ctx, q, "one", id)
		if err != nil || site.MutedUntilMS == nil || *site.MutedUntilMS != ms {
			t.Errorf("site %s muted until %v, want %d (%v)", id, site.MutedUntilMS, ms, err)
		}
	}
	for id, wantMS := range map[string]*int64{"linked": nil, "solo": new(until.UnixMilli())} {
		target, err := readTarget(ctx, q, "one", id)
		if err != nil {
			t.Fatal(err)
		}
		if (target.MutedUntilMS == nil) != (wantMS == nil) || wantMS != nil && *target.MutedUntilMS != *wantMS {
			t.Errorf("target %s muted until %v, want %v", id, target.MutedUntilMS, wantMS)
		}
	}
}
