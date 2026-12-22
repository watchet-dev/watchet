package backups

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

func publicationFixture(t *testing.T, c clock.Clock) (*Storage, repoStorage, *repositoryState) {
	t.Helper()
	d, err := db.Open(t.Context(), db.Options{Clock: c, Path: filepath.Join(t.TempDir(), "db.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close(context.WithoutCancel(t.Context())) })
	if err := d.Write(t.Context(), func(tx *db.Tx) error {
		_, err := tx.ExecContext(t.Context(), `CREATE TABLE workspaces(id TEXT, limit_backup_gb INTEGER);
INSERT INTO workspaces VALUES ('workspace', 1)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s := NewStorage(t.TempDir(), d, c, nil)
	s.policy = &storagePolicy{storage: s, repos: make(map[string]*repositoryState), config: PolicyConfig{
		Space:  func(string) (int64, int64, error) { return 100 << 30, 100 << 30, nil },
		Inodes: func(string) (int64, int64, error) { return 0, 0, nil },
	}}
	initialized := c.Now().UnixMilli()
	repo := repoStorage{policyRepo: policyRepo{id: "repo", server: "fixture", workspace: "workspace"}, initializedMS: &initialized}
	for _, dir := range []string{"index", ".tmp"} {
		if err := os.MkdirAll(filepath.Join(s.root, repo.server, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return s, repo, s.policy.track(repo.policyRepo)
}

func TestS5_BUD_2_ReserveSamplesDiskWithReservationLock(t *testing.T) {
	s, repo, state := publicationFixture(t, clock.Real())
	sampledOutsideLock := false
	s.policy.config.Space = func(string) (int64, int64, error) {
		if s.policy.mu.TryLock() {
			sampledOutsideLock = true
			s.policy.mu.Unlock()
		}
		return 100 << 30, 100 << 30, nil
	}
	reservation, err := s.policy.reserve(t.Context(), state, repo.workspace, "data", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer reservation.finish(false)
	if sampledOutsideLock {
		t.Fatal("disk space was sampled outside the reservation lock")
	}
}

type receiptClock struct {
	clock.Clock
	samples chan struct{}
}

func (c receiptClock) Now() time.Time {
	select {
	case c.samples <- struct{}{}:
	default:
	}
	return c.Clock.Now()
}

func TestS5_TOK_5_ReceiptFollowsPublicationCutoff(t *testing.T) {
	fake := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	c := receiptClock{Clock: fake, samples: make(chan struct{}, 1)}
	s, repo, state := publicationFixture(t, fake)
	s.clock = c
	const data = "waiting to publish"
	name := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
	ctx := context.WithValue(t.Context(), readScopeKey{}, readGrant{repo: repo})
	r := httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(data))
	r.SetPathValue("server", repo.server)
	r.SetPathValue("type", "index")
	r.SetPathValue("name", name)
	state.files.Lock()
	done := make(chan error, 1)
	go func() { done <- s.upload(httptest.NewRecorder(), r) }()
	select {
	case <-c.samples:
	case <-time.After(100 * time.Millisecond):
	}
	cutoff := fake.Now()
	fake.Advance(time.Second)
	state.files.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(s.root, repo.server, "index", name))
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().After(cutoff) {
		t.Fatalf("upload appears in the view taken before publication: %v", info.ModTime())
	}
}

func TestS5_BUD_3_CancelledPublicationAndDeletionLeaveFileGate(t *testing.T) {
	s, repo, state := publicationFixture(t, clock.Real())
	disk := diskObjects{base: s.base, server: repo.server}
	name := strings.Repeat("a", 64)
	state.files.Lock()
	defer state.files.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, run := range map[string]func() error{
		"publish": func() error {
			_, err := s.land(ctx, disk, objectRef{"index", name}, &spoolFile{}, state, nil)
			return err
		},
		"delete": func() error { return s.policy.remove(ctx, repo.policyRepo, disk, objectRef{"index", name}) },
	} {
		t.Run(name, func(t *testing.T) {
			done := make(chan error, 1)
			go func() { done <- run() }()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("cancelled request was accepted")
				}
			case <-time.After(200 * time.Millisecond):
				t.Fatal("cancelled request continued waiting on the file gate")
			}
		})
	}
}

func TestS5_VAL_3_AlertsNameJobByLabel(t *testing.T) {
	job := scheduleJob{job: "job", slug: "w", source: "app", serverName: "web-1"}
	if got := jobEvent(job, "backup_failed", "").SourceName; got != "app @ web-1" {
		t.Fatalf("without a label = %q", got)
	}
	job.label = "Shop orders"
	if got := jobEvent(job, "backup_failed", "").SourceName; got != "Shop orders @ web-1" {
		t.Fatalf("with a label = %q", got)
	}
}
