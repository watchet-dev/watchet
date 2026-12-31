package backups_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/gateway"
)

// brakeFixture is a repository with files of 50 MiB each and maintenance windows a week apart.
type brakeFixture struct {
	storageFixture
	m *policyModule
}

func newBrakeFixture(t *testing.T) brakeFixture {
	t.Helper()
	f, m := newPolicyFixture(t)
	return brakeFixture{f, m}
}

func (f brakeFixture) add(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(f.root, "restic", f.server, "index", nameOf(name))
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, 50<<20); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.m.storage.RescanStorage(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// window opens a maintenance window some days later and deletes the files in it: accepted ones, then refused ones.
func (f brakeFixture) window(t *testing.T, days int, accepted, refused []string) {
	t.Helper()
	f.hub.Clock().Advance(time.Duration(days) * 24 * time.Hour)
	agent := connectPolicyAgent(t, f.storageFixture, f.m)
	if _, err := f.m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{Redeliver: true}); err != nil {
		t.Fatal(err)
	}
	alerts := f.m.spy.count("backup_mass_delete")
	for _, name := range accepted {
		f.do(t, "DELETE", "index/"+nameOf(name), nil, 200)
	}
	for _, name := range refused {
		f.do(t, "DELETE", "index/"+nameOf(name), nil, 403)
	}
	if got := f.m.spy.count("backup_mass_delete") - alerts; got != min(1, len(refused)) {
		t.Fatalf("mass delete alerts = %d after %d refusals", got, len(refused))
	}
	agent.Disconnect()
	waitPolicy(t, func() bool { return !f.m.app.Gateway.Connected(f.server) })
}

func files(prefix string, n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("%s-%d", prefix, i)
	}
	return names
}

// Deleting a little under half of a repository in every window is one large cleanup: over four weeks the repository
// may not shrink below half of what it held (S5-POL-5).
func TestS5_POL_5_BrakeCountsSeveralWeeks(t *testing.T) {
	f := newBrakeFixture(t)
	all := files("dump", 20)
	f.add(t, all...)
	f.window(t, 0, all[:8], nil)
	f.window(t, 7, all[8:10], all[10:11])
	f.window(t, 7, nil, all[10:11])
	// Four weeks after the large window the repository is measured against what it holds now.
	f.window(t, 22, all[10:15], all[15:16])

	f.hub.Exec(t, "UPDATE backup_repos SET large_cleanup_allowed=1 WHERE server_id=?", f.server)
	more := files("more", 10)
	f.add(t, more...)
	f.window(t, 7, append(all[15:20:20], more[:6]...), nil)
	f.window(t, 7, more[6:8], more[8:9]) // 200 MiB left: an allowed cleanup is not held against the next window
}

// A restart in the middle of a window changes nothing for the maintenance in it (S5-POL-6).
func TestS5_POL_6_BrakeSurvivesARestart(t *testing.T) {
	t.Parallel()
	f := newBrakeFixture(t)
	dumps := files("dump", 8)
	f.add(t, dumps...)
	f.window(t, 0, nil, nil)
	f.add(t, files("junk", 60)...)
	f.hub.Clock().Advance(7 * 24 * time.Hour)
	connectPolicyAgent(t, f.storageFixture, f.m)
	if _, err := f.m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{TimeoutS: 14400, Redeliver: true}); err != nil {
		t.Fatal(err)
	}
	remove := func(status int, name string) {
		t.Helper()
		f.do(t, "DELETE", "index/"+nameOf(name), nil, status)
	}
	remove(200, dumps[0])
	remove(200, dumps[1])
	// A killed hub would start with this.
	if rows := f.hub.Read(t, "SELECT window_deleted_bytes FROM backup_repos WHERE server_id=?", f.server); rows[0]["window_deleted_bytes"] != int64(100<<20) {
		t.Fatalf("saved deletes = %v", rows)
	}
	f.hub.Restart()
	remove(200, dumps[2])
	f.hub.Restart()
	remove(200, dumps[3])
	remove(403, dumps[4])
}

// A repository filled up before a window lends its size to no deletion in it: the limit follows what the repository
// held a week ago (S5-POL-5).
func TestS5_POL_5_BrakeIgnoresAFreshlyFilledRepository(t *testing.T) {
	f := newBrakeFixture(t)
	dumps := files("dump", 8)
	f.add(t, dumps...)
	f.window(t, 0, nil, nil)
	f.add(t, files("junk", 60)...)
	f.window(t, 7, dumps[:4], dumps[4:5])
}

// Retention that replaces as much as it adds never reaches the brake, on a new repository or a settled one.
func TestS5_POL_5_BrakeLetsRetentionWork(t *testing.T) {
	f := newBrakeFixture(t)
	for week := range 8 {
		f.add(t, files(fmt.Sprintf("week-%d", week), 7)...)
		var expired []string
		if week >= 2 {
			expired = files(fmt.Sprintf("week-%d", week-2), 7)
		}
		f.window(t, 7, expired, nil)
	}
}
