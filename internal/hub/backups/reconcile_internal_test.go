package backups

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
)

// A workspace's bucket that never answers holds the hourly reconcile up once: the hub's repositories come first, the
// others of that bucket are left out, and those of other buckets still get their turn (S5-HK-2, S14-STO-7).
func TestS5_HK_2_S14_STO_7_SlowBucketLeavesOthersTheirTurn(t *testing.T) {
	record := func(id, target string) policyRecord {
		return policyRecord{repo: policyRepo{id: id, place: repoPlace{storage: "bucket", target: target}}}
	}
	repos := []policyRecord{record("slow-1", "slow"), record("slow-2", "slow"), record("hub-1", ""), record("own-1", "own"), record("hub-2", "")}
	var seen []string
	err := reconcileInTurn(t.Context(), repos, time.Millisecond, func(ctx context.Context, record policyRecord) error {
		seen = append(seen, record.repo.id)
		if record.repo.place.target == "slow" {
			<-ctx.Done()
			return bucketFailure("list", ctx.Err())
		}
		until, limited := ctx.Deadline()
		if long := time.Until(until) > hubRepoLimit/2; !limited || long == record.repo.place.ownBucket() {
			t.Errorf("%s: limited = %t, until %s", record.repo.id, limited, until)
		}
		return ctx.Err()
	})
	if want := []string{"hub-1", "hub-2", "slow-1", "own-1"}; !slices.Equal(seen, want) {
		t.Fatalf("reconciled %v, want %v", seen, want)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
}

// Trash pruning gives up on a repository that something else holds once its time is over (S5-HK-1).
func TestS5_HK_1_PruningWaitsWithItsContext(t *testing.T) {
	s, repo, state := publicationFixture(t, clock.Real())
	state.files.Lock()
	defer state.files.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.policy.pruneTrash(ctx, repo.policyRepo, time.Now(), 30) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("pruning a busy repository = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("pruning a busy repository outlived its context")
	}
}
