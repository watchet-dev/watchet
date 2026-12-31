package sites

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites/domain"
)

type fakeLookup struct {
	mu      sync.Mutex
	answers map[string]domain.Result
	asked   map[string]int
}

func (f *fakeLookup) Lookup(_ context.Context, name string) domain.Result {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked[name]++
	if answer, found := f.answers[name]; found {
		return answer
	}
	return domain.Result{State: domain.Absent, Source: "rdap"}
}

func (f *fakeLookup) set(name string, r domain.Result) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[name] = r
}

func (f *fakeLookup) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[name]
}

func domainService(t *testing.T) (*Service, *clock.Fake, *fakeLookup) {
	t.Helper()
	d := testDB(t)
	c := clock.NewFake(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	log := slog.New(slog.DiscardHandler)
	engine := alerting.New(d, c, log, func() string { return "" })
	for _, source := range []string{"site", "ssl"} {
		if err := engine.RegisterSource(source, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := registerKinds(engine); err != nil {
		t.Fatal(err)
	}
	lookups := &fakeLookup{answers: map[string]domain.Result{}, asked: map[string]int{}}
	return &Service{db: d, clock: c, log: log, engine: engine, domains: lookups}, c, lookups
}

func registered(at time.Time) domain.Result {
	return domain.Result{State: domain.Registered, Expires: at, Source: "rdap"}
}

func seedTargets(t *testing.T, s *Service, ws string, targets ...SSLTarget) {
	t.Helper()
	if err := s.db.Write(t.Context(), func(tx *db.Tx) error {
		for _, target := range targets {
			if target.Port == 0 {
				target.Port = 443
			}
			if err := insertTarget(tx.Context(), tx, ws, target); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func execTest(t *testing.T, s *Service, query string, args ...any) {
	t.Helper()
	if err := s.db.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(tx.Context(), query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func runDomains(t *testing.T, s *Service) {
	t.Helper()
	if err := s.checkDomains(t.Context()); err != nil {
		t.Fatal(err)
	}
}

type domainRow struct {
	domain, err string
	expires     *int64
	checked     *int64
}

func targetDomain(t *testing.T, s *Service, id string) domainRow {
	t.Helper()
	var row domainRow
	if err := s.db.Reader().QueryRowContext(t.Context(),
		"SELECT domain,domain_error,domain_expires_ms,domain_checked_ms FROM ssl_targets WHERE id=?", id).
		Scan(&row.domain, &row.err, &row.expires, &row.checked); err != nil {
		t.Fatal(err)
	}
	return row
}

type incidentRow struct{ severity, state string }

func domainIncidents(t *testing.T, s *Service, id string) []incidentRow {
	t.Helper()
	items, err := collect(t.Context(), s.db.Reader(), `SELECT severity,state FROM incidents
 WHERE source_type='ssl' AND kind='domain_expiry' AND source_id=? ORDER BY started_ms,id`,
		func(row scanner) (i incidentRow, err error) {
			err = row.Scan(&i.severity, &i.state)
			return i, err
		}, id)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestS12_ALR_1_DomainLevels(t *testing.T) {
	t.Parallel()
	s, _, _ := domainService(t)
	if kind, found := s.engine.Kind(domainExpiry); !found || kind.SourceType != "ssl" || kind.Severity != alerting.Warning || !kind.DefaultOn {
		t.Fatalf("domain_expiry kind: %+v", kind)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		days     int
		open     bool
		severity alerting.Severity
		reason   string
	}{
		{31, false, alerting.Warning, "example.com expires in 31 days (2027-01-16)"},
		{30, true, alerting.Warning, "example.com expires in 30 days (2027-01-15)"},
		{8, true, alerting.Warning, "example.com expires in 8 days (2026-12-24)"},
		{7, true, alerting.Critical, "example.com expires in 7 days (2026-12-23)"},
		{-1, true, alerting.Critical, "example.com expired on 2026-12-15"},
	} {
		action := domainAction("example.com", now.AddDate(0, 0, tc.days).UnixMilli(), now, 30, 7)
		if action.kind != domainExpiry || action.open != tc.open || action.severity != tc.severity || action.reason != tc.reason ||
			tc.open && action.value != float64(tc.days) {
			t.Errorf("%d days: %+v", tc.days, action)
		}
	}
}

func TestS12_LKP_4_S12_ALR_1_OneLookupPerDomainOneIncidentPerTarget(t *testing.T) {
	t.Parallel()
	s, c, lookups := domainService(t)
	ctx := t.Context()
	site := testSite("secure")
	site.URL = "https://www.example.com"
	if err := s.db.Write(ctx, func(tx *db.Tx) error {
		if err := insertSite(ctx, tx, "one", site); err != nil {
			return err
		}
		if err := insertTarget(ctx, tx, "one", SSLTarget{ID: "auto", Host: "www.example.com", Port: 443, Enabled: true, AutoCreated: true}); err != nil {
			return err
		}
		return insertLink(ctx, tx, "one", "auto", "secure")
	}); err != nil {
		t.Fatal(err)
	}
	seedTargets(t, s, "one", SSLTarget{ID: "apex", Host: "example.com", Enabled: true, CheckDomain: true})
	seedTargets(t, s, "two",
		SSLTarget{ID: "shop", Host: "shop.example.com", Enabled: true, CheckDomain: true},
		SSLTarget{ID: "off", Host: "off.example.org", Enabled: true},
		SSLTarget{ID: "ip", Host: "192.0.2.10", Enabled: true, CheckDomain: true})
	expires := c.Now().AddDate(0, 0, 20)
	lookups.set("example.com", registered(expires))

	runDomains(t, s)
	for name, want := range map[string]int{"example.com": 1, "www.example.com": 1, "shop.example.com": 1, "off.example.org": 0} {
		if got := lookups.count(name); got != want {
			t.Errorf("%s asked %d times, want %d", name, got, want)
		}
	}
	for _, id := range []string{"auto", "apex", "shop"} {
		row := targetDomain(t, s, id)
		if row.domain != "example.com" || row.err != "" || row.expires == nil || *row.expires != expires.UnixMilli() || row.checked == nil {
			t.Errorf("%s: %+v", id, row)
		}
		if got := domainIncidents(t, s, id); len(got) != 1 || got[0] != (incidentRow{"warning", "open"}) {
			t.Errorf("%s incidents: %+v", id, got)
		}
	}
	if row := targetDomain(t, s, "ip"); row.err != "not_public" || row.checked == nil {
		t.Errorf("ip: %+v", row)
	}
	if row := targetDomain(t, s, "off"); row.checked != nil || len(domainIncidents(t, s, "off")) != 0 {
		t.Errorf("off: %+v", row)
	}

	runDomains(t, s)
	if lookups.count("example.com") != 1 {
		t.Fatal("a fresh answer was asked for again")
	}

	c.Advance(14 * 24 * time.Hour)
	runDomains(t, s)
	if lookups.count("example.com") != 2 {
		t.Fatalf("example.com asked %d times after 14 days", lookups.count("example.com"))
	}
	for _, id := range []string{"auto", "apex", "shop"} {
		if got := domainIncidents(t, s, id); len(got) != 1 || got[0] != (incidentRow{"critical", "open"}) {
			t.Errorf("%s was not escalated: %+v", id, got)
		}
	}

	lookups.set("example.com", registered(c.Now().AddDate(1, 0, 0)))
	c.Advance(2 * 24 * time.Hour)
	runDomains(t, s)
	for _, id := range []string{"auto", "apex", "shop"} {
		if got := domainIncidents(t, s, id); len(got) != 1 || got[0].state != "resolved" {
			t.Errorf("%s was not resolved after renewal: %+v", id, got)
		}
	}
}

func TestS12_ALR_2_S12_LKP_6_FailuresChangeNoAlert(t *testing.T) {
	t.Parallel()
	s, c, lookups := domainService(t)
	seedTargets(t, s, "one", SSLTarget{ID: "apex", Host: "example.com", Enabled: true, CheckDomain: true})
	expires := c.Now().AddDate(0, 0, 10)
	lookups.set("example.com", registered(expires))
	runDomains(t, s)

	c.Advance(24 * time.Hour)
	lookups.set("example.com", domain.Result{State: domain.Failed, Source: "rdap", Error: domain.ErrUnreachable})
	runDomains(t, s)
	if row := targetDomain(t, s, "apex"); row.err != "unreachable" || row.expires == nil || *row.expires != expires.UnixMilli() {
		t.Fatalf("after a failure: %+v", row)
	}
	if got := domainIncidents(t, s, "apex"); len(got) != 1 || got[0] != (incidentRow{"warning", "open"}) {
		t.Fatalf("a failure changed the alert: %+v", got)
	}
	var fails int
	var checked, next int64
	lookupRow := func() {
		t.Helper()
		if err := s.db.Reader().QueryRowContext(t.Context(), "SELECT fails,checked_ms,next_ms FROM domain_lookups WHERE name='example.com'").
			Scan(&fails, &checked, &next); err != nil {
			t.Fatal(err)
		}
	}
	lookupRow()
	if fails != 1 || next-checked != time.Hour.Milliseconds() {
		t.Fatalf("first failure: fails=%d, retry in %v", fails, time.Duration(next-checked)*time.Millisecond)
	}
	c.Advance(time.Hour)
	runDomains(t, s)
	lookupRow()
	if fails != 2 || next-checked != 2*time.Hour.Milliseconds() {
		t.Fatalf("second failure: fails=%d, retry in %v", fails, time.Duration(next-checked)*time.Millisecond)
	}

	c.Advance(2 * time.Hour)
	lookups.set("example.com", domain.Result{State: domain.Registered, Source: "whois"})
	runDomains(t, s)
	if row := targetDomain(t, s, "apex"); row.err != "no_date" || row.domain != "example.com" {
		t.Fatalf("registration without a date: %+v", row)
	}
	if got := domainIncidents(t, s, "apex"); len(got) != 1 || got[0] != (incidentRow{"warning", "open"}) {
		t.Fatalf("a registration without a date changed the alert: %+v", got)
	}

	seedTargets(t, s, "one", SSLTarget{ID: "fresh", Host: "fresh.example.net", Enabled: true, CheckDomain: true})
	lookups.set("fresh.example.net", domain.Result{State: domain.Failed, Source: "rdap", Error: domain.ErrTimeout})
	runDomains(t, s)
	if row := targetDomain(t, s, "fresh"); row.err != "timeout" || row.domain != "" || row.expires != nil {
		t.Fatalf("never answered: %+v", row)
	}
}

func TestS12_ALR_3_KnownDateWarnsWhileLookupsFail(t *testing.T) {
	t.Parallel()
	s, c, lookups := domainService(t)
	seedTargets(t, s, "one", SSLTarget{ID: "apex", Host: "example.com", Enabled: true, CheckDomain: true})
	lookups.set("example.com", registered(c.Now().AddDate(0, 0, 60)))
	runDomains(t, s)
	lookups.set("example.com", domain.Result{State: domain.Failed, Source: "whois", Error: domain.ErrUnreachable})
	for _, step := range []struct {
		days int
		want []incidentRow
	}{
		{29, nil},
		{2, []incidentRow{{"warning", "open"}}},
		{23, []incidentRow{{"critical", "open"}}},
		{8, []incidentRow{{"critical", "open"}}},
	} {
		c.Advance(time.Duration(step.days) * 24 * time.Hour)
		runDomains(t, s)
		if got := domainIncidents(t, s, "apex"); !slices.Equal(got, step.want) {
			t.Fatalf("%d days later: %+v, want %+v", step.days, got, step.want)
		}
	}
	// A date the registry did not confirm never resolves the alert.
	execTest(t, s, "UPDATE domain_lookups SET expires_ms=expires_ms+?", (365 * 24 * time.Hour).Milliseconds())
	c.Advance(24 * time.Hour)
	runDomains(t, s)
	if got := domainIncidents(t, s, "apex"); len(got) != 1 || got[0].state != "open" {
		t.Fatalf("an unconfirmed date resolved the alert: %+v", got)
	}
}

func TestS2_SSL_7_LowerThresholdIsNoDomainRenewal(t *testing.T) {
	t.Parallel()
	s, c, lookups := domainService(t)
	seedTargets(t, s, "one", SSLTarget{ID: "shop", Host: "shop.example.com", Port: 443, Enabled: true, CheckDomain: true})
	lookups.set("example.com", registered(c.Now().AddDate(0, 0, 20)))
	runDomains(t, s)
	reason := func() string {
		t.Helper()
		// Both incidents open in one millisecond of the fake clock, where a parallel test can put their IDs out of order.
		found, err := collect(t.Context(), s.db.Reader(), "SELECT last_reason FROM incidents WHERE state='resolved' ORDER BY rowid DESC",
			func(row scanner) (text string, err error) { return text, row.Scan(&text) })
		if err != nil || len(found) == 0 {
			t.Fatalf("no resolved incident: %v", err)
		}
		return found[0]
	}
	// Another reading of the same date with a lower threshold, then a renewal.
	execTest(t, s, `INSERT INTO settings (id,domain_warn_d,domain_crit_d,created,updated) VALUES ('global',10,3,1,1)
 ON CONFLICT (id) DO UPDATE SET domain_warn_d=10,domain_crit_d=3`)
	execTest(t, s, "UPDATE ssl_targets SET domain_checked_ms=1")
	runDomains(t, s)
	if got := reason(); got != thresholdCleared {
		t.Errorf("a lower threshold resolved with %q", got)
	}
	execTest(t, s, "UPDATE settings SET domain_warn_d=30,domain_crit_d=7")
	execTest(t, s, "UPDATE ssl_targets SET domain_checked_ms=1")
	runDomains(t, s)
	lookups.set("example.com", registered(c.Now().AddDate(1, 0, 0)))
	execTest(t, s, "UPDATE domain_lookups SET next_ms=1")
	runDomains(t, s)
	if got := reason(); got == thresholdCleared {
		t.Errorf("a renewal resolved with %q", got)
	}
}

func TestS12_CFG_2_OnlyTargetsWhoseChecksRun(t *testing.T) {
	t.Parallel()
	s, _, lookups := domainService(t)
	ctx := t.Context()
	site := testSite("paused")
	site.URL = "https://paused.example.com"
	if err := s.db.Write(ctx, func(tx *db.Tx) error {
		if err := insertSite(ctx, tx, "one", site); err != nil {
			return err
		}
		if err := insertTarget(ctx, tx, "one", SSLTarget{ID: "auto", Host: "paused.example.com", Port: 443, Enabled: true, AutoCreated: true}); err != nil {
			return err
		}
		return insertLink(ctx, tx, "one", "auto", "paused")
	}); err != nil {
		t.Fatal(err)
	}
	execTest(t, s, "UPDATE sites SET paused=1 WHERE id='paused'")
	seedTargets(t, s, "one", SSLTarget{ID: "disabled", Host: "disabled.example.com", CheckDomain: true})
	seedTargets(t, s, "two", SSLTarget{ID: "suspended", Host: "suspended.example.com", Enabled: true, CheckDomain: true})
	execTest(t, s, "UPDATE workspaces SET status='suspended' WHERE id='two'")
	runDomains(t, s)
	for _, name := range []string{"paused.example.com", "disabled.example.com", "suspended.example.com", "example.com"} {
		if n := lookups.count(name); n != 0 {
			t.Errorf("%s asked %d times", name, n)
		}
	}
}

func TestS12_LKP_4_NextLookupAtTheNamesSlot(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	slot := nextDaily("example.com", start).Sub(start.Truncate(24*time.Hour)) % (24 * time.Hour)
	for hour := range 48 {
		now := start.Add(time.Duration(hour)*time.Hour + 17*time.Minute)
		next := nextDaily("example.com", now)
		if next.Before(now.Add(12*time.Hour)) || !next.Before(now.Add(36*time.Hour)) ||
			next.Sub(next.Truncate(24*time.Hour)) != slot {
			t.Fatalf("from %v: next %v, slot %v", now, next, slot)
		}
	}
	if nextDaily("example.org", start).Equal(nextDaily("example.com", start)) {
		t.Error("two names share a slot")
	}
}

func TestS12_PRN_1_PruneUnusedLookups(t *testing.T) {
	t.Parallel()
	s, c, _ := domainService(t)
	now := c.Now()
	old, recent := now.AddDate(0, 0, -31).UnixMilli(), now.AddDate(0, 0, -29).UnixMilli()
	execTest(t, s, `INSERT INTO domain_lookups (name,state,checked_ms,next_ms) VALUES
 ('old.example.com','absent',?,?),('recent.example.com','absent',?,?)`, old, old, recent, recent)
	if err := s.prune(t.Context(), now, now); err != nil {
		t.Fatal(err)
	}
	names, err := collect(t.Context(), s.db.Reader(), "SELECT name FROM domain_lookups ORDER BY name", func(row scanner) (name string, err error) {
		err = row.Scan(&name)
		return name, err
	})
	if err != nil || len(names) != 1 || names[0] != "recent.example.com" {
		t.Fatalf("after pruning: %v, %v", names, err)
	}
}

func TestS12_LKP_6_S12_API_1_FailedRefreshKeepsTheDate(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC).UnixMilli()
	in10, in90, ago := now+10*24*time.Hour.Milliseconds(), now+90*24*time.Hour.Milliseconds(), now-24*time.Hour.Milliseconds()
	for _, tc := range []struct {
		err     string
		expires *int64
		want    string
	}{
		{"", &in90, "ok"},
		{"unreachable", &in90, "ok"},
		{"rate_limited", &in10, "expiring"},
		{"timeout", &ago, "expired"},
		{"rate_limited", nil, "error"},
		{"not_found", nil, "error"},
		{"no_date", nil, "unknown"},
		{"not_public", nil, "skipped"},
	} {
		target := SSLTarget{Enabled: true, DomainOn: true, DomainError: tc.err, DomainExpiresMS: tc.expires, DomainCheckedMS: &now}
		if got, _ := domainView(target, now, 30); got != tc.want {
			t.Errorf("error %q, date %v: %s, want %s", tc.err, tc.expires != nil, got, tc.want)
		}
	}
}
