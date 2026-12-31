package backups

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

const (
	lockExtendEvery = 7 * 24 * time.Hour
	lockExtraDays   = 7
	hubRetryAfter   = 60 * time.Second
	checkTimeout    = 10 * time.Second
	// hubCheckEvery is how often a bucket that passed is read again: its settings can change at the provider.
	hubCheckEvery = time.Hour
	noVersioning  = "versioning must be enabled on the hub backup bucket"
)

// HubBucket is the hub's own bucket from WATCHET_BACKUP_S3_* (S14-CFG-1).
type HubBucket struct {
	S3        s3.Config
	Prefix    string
	HTTP      *http.Client
	TrashDays int
}

type hubBucket struct {
	client    *s3.Client
	config    s3.Config
	prefix    string
	trashDays int
	mu        sync.Mutex
	state     hubBucketState
}

type hubBucketState struct {
	ok bool
	// unversioned is a bucket in use that lost its versioning: a delete would be final, so none is accepted, while dumps
	// go on (S14-HUB-4).
	unversioned bool
	checked     time.Time
	// told is set once the incident about versioning follows this state.
	told       bool
	err        string
	versioning string
	lock       s3.LockConfig
}

// UseHubBucket keeps new hub repositories, and moves the disk ones, in a bucket (S14-HUB-3, S14-MOV-1). Settings
// the client refuses leave the bucket unavailable with that error.
func (s *Storage) UseHubBucket(cfg HubBucket) {
	client, err := s3.New(cfg.S3, cfg.HTTP, s.clock.Now)
	s.hub = &hubBucket{client: client, config: cfg.S3, prefix: cfg.Prefix, trashDays: cfg.TrashDays}
	if err != nil {
		s.hub.state.err = err.Error()
	}
}

// CheckHubBucket checks the hub bucket once; the CLI calls it before it reads a repository there.
func (s *Storage) CheckHubBucket(ctx context.Context) error {
	if s.hub == nil {
		return nil
	}
	if err := s.readHubBucket(ctx); err != nil {
		return err
	}
	if state := s.hub.current(); !state.ok {
		return errors.New("hub backup bucket: " + state.err)
	}
	return nil
}

func (s *Storage) readHubBucket(ctx context.Context) error {
	holds, err := hubBucketHolds(ctx, s.db.Reader())
	if err == nil {
		s.hub.check(ctx, s.clock, holds)
	}
	return err
}

// check reads versioning and Object Lock (S14-HUB-1, S14-LCK-1). A bucket that passed before and does not answer now
// keeps its state.
func (h *hubBucket) check(ctx context.Context, c clock.Clock, holds bool) {
	if h.client == nil {
		return
	}
	ctx, cancel := clock.WithTimeout(ctx, c, checkTimeout)
	defer cancel()
	state := hubBucketState{checked: c.Now()}
	versioning, err := h.client.Versioning(ctx)
	if err == nil {
		state.versioning = versioning
		state.lock, err = h.client.ObjectLock(ctx)
	}
	switch {
	case err != nil:
		state.err = err.Error()
	case versioning != "Enabled" && !holds:
		state.err = noVersioning
	default:
		state.ok = true
		if state.unversioned = versioning != "Enabled"; state.unversioned {
			state.err = noVersioning
		}
		if state.lock.Enabled {
			if state.lock.Mode == "" {
				state.lock.Mode = "GOVERNANCE"
			}
			state.lock.Days = h.trashDays + lockExtraDays
		}
	}
	h.mu.Lock()
	if err == nil || !h.state.ok {
		h.state = state
	}
	h.mu.Unlock()
	if state.err != "" {
		slog.WarnContext(ctx, "hub backup bucket check failed", "bucket", h.config.Bucket, "error", state.err)
	}
}

func (h *hubBucket) current() hubBucketState {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state
}

// lockFor is the retention a put or an extension sets (S14-LCK-2).
func (h *hubBucket) lockFor(now time.Time) *s3.Lock {
	state := h.current()
	if !state.lock.Enabled {
		return nil
	}
	return &s3.Lock{Mode: state.lock.Mode, Until: now.AddDate(0, 0, state.lock.Days)}
}

// hubObjects is a hub-target repository in the hub bucket, under <prefix><server id>/.
func (s *Storage) hubObjects(repo policyRepo) (*bucketObjects, error) {
	if s.hub == nil {
		return nil, errors.New("the repository is in the hub bucket but WATCHET_BACKUP_S3_ENDPOINT is not set")
	}
	if !s.hub.current().ok {
		return nil, storageUnavailable(hubRetryAfter)
	}
	b := &bucketObjects{
		client: s.hub.client, prefix: s.hub.prefix + repo.server + "/", spoolDir: s.spoolDir,
		versioned: true, hub: true, lock: s.hub.lockFor, now: s.clock.Now,
	}
	if repo.place.moveStartedMS != nil {
		b.moveFrom = *repo.place.moveStartedMS
		if repo.place.movedMS != nil {
			b.moveTo = *repo.place.movedMS
		}
	}
	return b, nil
}

// recordHubBucket keeps the bucket the hub repositories are in, and refuses a start that names another
// (S14-HUB-2).
func (s *Storage) recordHubBucket(ctx context.Context) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		recorded, err := readHubBucketRecord(ctx, tx)
		found := err == nil
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
		var current hubBucketRecord
		if s.hub != nil {
			current = hubBucketRecord{endpoint: s.hub.config.Endpoint, bucket: s.hub.config.Bucket, prefix: s.hub.prefix}
		}
		if found && recorded.bucket == current.bucket && recorded.prefix == current.prefix &&
			endpointKey(recorded.endpoint) == endpointKey(current.endpoint) {
			return nil
		}
		if found {
			used, err := hubBucketInUse(ctx, tx)
			if err != nil {
				return err
			}
			if used {
				return fmt.Errorf("backup repositories are in bucket %s at %s; WATCHET_BACKUP_S3_* must name it",
					recorded.bucket, recorded.endpoint)
			}
		}
		return writeHubBucketRecord(ctx, tx, s.hub != nil, current)
	})
}

// endpointKey is an endpoint's scheme and host, so one written in capitals or with a trailing "/" names the same.
func endpointKey(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return endpoint
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// RegisterBuckets installs the jobs of the hub bucket and of workspace buckets.
func (s *Service) RegisterBuckets(runner *jobs.Runner) error {
	for _, job := range []jobs.Job{
		{Name: "backups_hub_bucket", Schedule: jobs.Every(time.Minute), Timeout: time.Minute, Run: s.checkHubBucket},
		{Name: "backups_move", Schedule: jobs.Every(time.Minute), Timeout: moveRunLimit + 5*time.Minute, Run: s.moveRepositories},
		{Name: "backups_lock", Schedule: jobs.Every(time.Hour), Timeout: 50 * time.Minute, Run: s.extendLocks},
		{Name: "backups_targets", Schedule: jobs.Every(time.Minute), Timeout: 30 * time.Minute, Run: s.applyTargets, OwnAlert: true},
	} {
		if err := runner.Register(job); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) checkHubBucket(ctx context.Context) error {
	if s.hub == nil {
		return nil
	}
	if before := s.hub.current(); before.ok && before.told && !before.unversioned && s.clock.Now().Before(before.checked.Add(hubCheckEvery)) {
		return nil
	}
	if err := s.readHubBucket(ctx); err != nil {
		return err
	}
	state := s.hub.current()
	if state.told || !state.ok && state.err != noVersioning {
		return nil // the bucket did not answer
	}
	if err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
		e := alerting.Event{
			SourceType: "hub", SourceID: "hub", SourceName: "Backup storage", Kind: "backup_bucket_unversioned",
			Severity: alerting.Critical, URL: "/admin/backups", At: tx.Now(),
			Reason: "versioning is off on the hub backup bucket",
		}
		if state.unversioned {
			return s.policy.alerts.Open(ctx, tx, e)
		}
		e.Reason = "the hub backup bucket has versioning, or holds no repository"
		return s.policy.alerts.Resolve(ctx, tx, e)
	}); err != nil {
		return err
	}
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.state.told = true
	return nil
}

// deletesFinal reports a repository whose storage would not keep a deleted file (S14-HUB-4).
func (s *Storage) deletesFinal(place repoPlace) bool {
	return s.hub != nil && !place.ownBucket() && !place.onDisk() && s.hub.current().unversioned
}

// refreshVersioning notices that a workspace turned versioning on in its own bucket since the last probe. Reads name
// versions from then on, so the key has to be able to read them. Versioning turned off changes nothing: the versions
// there still are the trash.
func (s *Service) refreshVersioning(ctx context.Context, repo policyRepo, objects repoObjects) error {
	bucket, ok := objects.(*bucketObjects)
	if !ok || bucket.hub {
		return nil
	}
	versioning, err := bucket.client.Versioning(ctx)
	if err != nil || versioning != "Enabled" || bucket.versioned {
		return nil //nolint:nilerr // a bucket that does not tell keeps what the probe read
	}
	config, err := bucket.client.Head(ctx, bucket.prefix+"config", "")
	if err != nil {
		return nil //nolint:nilerr // as above
	}
	// A file from before the versioning has the version "null", which not every store names.
	version := cmp.Or(config.VersionID, "null")
	if readable, err := versionsReadable(ctx, bucket.client, bucket.prefix+"config", version); err != nil || !readable {
		return nil //nolint:nilerr // as above
	}
	bucket.versioned = true
	return s.db.WriteLow(ctx, func(tx *db.Tx) error { return writeTargetVersioning(ctx, tx, repo.place.target, versioning) })
}

// extendLocks keeps current objects of hub-bucket repositories locked for the trash period (S14-LCK-3).
func (s *Service) extendLocks(ctx context.Context) error {
	if s.hub == nil || s.hub.lockFor(s.clock.Now()) == nil {
		return nil
	}
	repos, err := reposToRelock(ctx, s.db.Reader(), s.clock.Now().Add(-lockExtendEvery).UnixMilli())
	if err != nil {
		return err
	}
	var result error
	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		if err := s.extendLock(ctx, repo); err != nil {
			result = errors.Join(result, fmt.Errorf("extend backup locks of %s: %w", repo.id, err))
		}
	}
	return result
}

// maxRefusedLocks is how many objects may refuse a new date before the hub gives up on a key that extends none.
const maxRefusedLocks = 1000

func (s *Service) extendLock(ctx context.Context, repo policyRepo) error {
	b, err := s.hubObjects(repo)
	if err != nil {
		return err
	}
	lock := s.hub.lockFor(s.clock.Now())
	if lock == nil {
		return nil
	}
	extended, unknown := 0, 0
	var refused error
	if err := s.hub.client.List(ctx, b.prefix, func(item s3.Listed) error {
		if strings.HasPrefix(item.Key, b.prefix+"locks/") {
			return nil
		}
		err := s.hub.client.Retain(ctx, item.Key, "", *lock)
		if err == nil {
			extended++
			return nil
		}
		if s3.StatusOf(err) == 0 {
			return err
		}
		// A retention cannot be shortened: after the trash days went down, objects are locked past the new date.
		object, headErr := s.hub.client.Head(ctx, item.Key, "")
		if headErr != nil {
			return err
		}
		if object.LockedUntil.IsZero() {
			// S3 tells the date only to a key with s3:GetObjectRetention. The others are extended all the same, unless
			// the key seems to extend nothing.
			unknown++
			refused = fmt.Errorf("%w (the end of the lock of %d objects cannot be read, the key may lack s3:GetObjectRetention)", err, unknown)
			if extended == 0 && unknown == maxRefusedLocks {
				return refused
			}
			return nil
		}
		if object.LockedUntil.Before(lock.Until.Truncate(time.Second)) {
			return err
		}
		return nil
	}); err != nil {
		return err
	}
	if refused != nil {
		return refused
	}
	return s.db.WriteLow(ctx, func(tx *db.Tx) error {
		return markLockExtended(ctx, tx, repo.id, tx.Now().UnixMilli())
	})
}

// HubBucketStatus is the hub bucket on the admin storage route (S14-API-6).
type HubBucketStatus struct {
	Endpoint   string `json:"endpoint"`
	Bucket     string `json:"bucket"`
	Prefix     string `json:"prefix"`
	Region     string `json:"region"`
	OK         bool   `json:"ok"`
	Error      string `json:"error"`
	Versioning string `json:"versioning"`
	LockMode   string `json:"lock_mode"`
	LockDays   int    `json:"lock_days"`
}

// HubBucketStatus is nil when dumps are on the hub disk.
func (s *Storage) HubBucketStatus() *HubBucketStatus {
	if s.hub == nil {
		return nil
	}
	state := s.hub.current()
	out := &HubBucketStatus{
		Endpoint: s.hub.config.Endpoint, Bucket: s.hub.config.Bucket, Prefix: s.hub.prefix, Region: s.hub.config.Region,
		OK: state.ok, Error: state.err, Versioning: state.versioning,
	}
	if state.lock.Enabled {
		out.LockMode, out.LockDays = state.lock.Mode, state.lock.Days
	}
	return out
}
