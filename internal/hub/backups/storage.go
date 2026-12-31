package backups

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

const (
	resticPrefix    = "/api/watchet/restic/{server}"
	maxObjectBytes  = 128 << 20
	maxLockBytes    = 1 << 20 // restic's locks take a few hundred bytes
	copyBufferBytes = 256 << 10
	storageDeadline = 15 * time.Minute
	maxInFlight     = 4
	// A client that takes its answer slowly holds memory for as long as it likes, whatever credential it has.
	maxWorkspaceReads = 12
	maxReads          = 32
)

var (
	objectDirectories = []string{"data", "keys", "locks", "snapshots", "index"}
	basicRequired     = &httpx.Error{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required", Authenticate: `Basic realm="watchet"`}
	forbiddenStorage  = &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "access denied"}
	hubStorageOff     = &httpx.Error{Status: http.StatusForbidden, Code: "hub_storage_off", Message: ErrHubStorageOff.Error()}
	storageNotFound   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
)

// Storage serves the restic REST protocol over repositories on the hub disk or in buckets.
type Storage struct {
	base, root, trash, spoolDir string
	db                          *db.DB
	clock                       clock.Clock
	gateway                     *gateway.Gateway
	policy                      *storagePolicy
	metrics                     storageMetrics
	mu                          sync.Mutex
	inFlight                    map[string]int
	hub                         *hubBucket
	targets                     *targetBuckets
	servers                     *serverSessions
	landed                      landedSnapshots
	move                        moveProgress
}

type repoStorage struct {
	policyRepo
	initializedMS *int64
	archived      bool
}

func NewStorage(dir string, d *db.DB, c clock.Clock, gate *gateway.Gateway) *Storage {
	return &Storage{
		base: dir, root: filepath.Join(dir, "restic"), trash: filepath.Join(dir, "restic-trash"),
		spoolDir: filepath.Join(dir, "restic-spool"), db: d, clock: c, gateway: gate, inFlight: make(map[string]int),
	}
}

// Register installs the storage authenticator and its machine routes.
func (s *Storage) Register(r *httpx.Router, service *access.Service) error {
	if err := service.RegisterMachineAuth("restic", s.authenticate); err != nil {
		return err
	}
	policy := access.Machine("restic")
	opts := []httpx.RouteOption{
		httpx.Hosts(httpx.MachineHost), httpx.BodyLimit(maxObjectBytes), httpx.RawBody(),
		httpx.LongRead(storageDeadline), httpx.LongWrite(storageDeadline), httpx.Deadline(storageDeadline),
	}
	handle := func(pattern string, handler httpx.Handler, op storageOperation) {
		r.Handle(pattern, policy, handler, append(opts, httpx.ObserveStatus(s.observeRequest(op)))...)
	}
	handle("POST "+resticPrefix+"/{$}", s.create, storageCreate)
	handle("GET "+resticPrefix+"/config", s.download, storageRead)
	handle("POST "+resticPrefix+"/config", s.upload, storageCreate)
	handle("DELETE "+resticPrefix+"/config", s.deleteObject, storageDelete)
	handle("GET "+resticPrefix+"/{type}/{$}", s.list, storageList)
	handle("GET "+resticPrefix+"/{type}/{name}", s.download, storageRead)
	handle("POST "+resticPrefix+"/{type}/{name}", s.upload, storageCreate)
	handle("DELETE "+resticPrefix+"/{type}/{name}", s.deleteObject, storageDelete)
	return nil
}

// Stop saves the counters, so a maintenance window that outlives the restart goes on with what it deleted.
func (s *Storage) Stop(ctx context.Context) error {
	if s.policy == nil {
		return nil
	}
	return s.policy.flush(ctx)
}

// Start checks the filesystem layout and removes interrupted uploads before serving requests.
func (s *Storage) Start(ctx context.Context) error {
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(s.trash, 0o700); err != nil {
		return err
	}
	root, err := os.Stat(s.root)
	if err != nil {
		return err
	}
	trash, err := os.Stat(s.trash)
	if err != nil {
		return err
	}
	rootStat, rootOK := root.Sys().(*syscall.Stat_t)
	trashStat, trashOK := trash.Sys().(*syscall.Stat_t)
	if !rootOK || !trashOK || rootStat.Dev != trashStat.Dev {
		return errors.New("restic and restic-trash must be on one filesystem")
	}
	if err := s.emptySpool(); err != nil {
		return err
	}
	if err := s.recordHubBucket(ctx); err != nil {
		return err
	}
	if s.hub != nil {
		if err := s.readHubBucket(ctx); err != nil {
			return err
		}
	}
	files, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer files.Close()
	repos, err := os.ReadDir(s.root)
	if err != nil {
		return err
	}
	for _, repo := range repos {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !repo.IsDir() {
			continue
		}
		if err := clearUploads(files, filepath.Join(repo.Name(), ".tmp")); err != nil {
			slog.WarnContext(ctx, "unfinished uploads of a backup repository were not removed", "repository", repo.Name(), "error", err)
		}
	}
	if s.policy != nil {
		return s.policy.start(ctx)
	}
	return nil
}

// clearUploads removes what unfinished uploads left in a repository's upload directory.
func clearUploads(files *os.Root, tmp string) error {
	info, err := files.Lstat(tmp)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("repository upload directory is not a directory")
	}
	items, err := fs.ReadDir(files.FS(), tmp)
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := files.RemoveAll(filepath.Join(tmp, item.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (s *Storage) authenticate(r *http.Request) (access.Principal, func(), error) {
	user, password, ok := r.BasicAuth()
	if !ok || len(r.Header.Values("Authorization")) != 1 {
		return access.Principal{}, nil, basicRequired
	}
	if strings.HasPrefix(user, "read-") {
		return s.authenticateRead(r, user, password)
	}
	peer, release, err := s.gateway.AuthenticateHTTP(r)
	if err != nil {
		return access.Principal{}, release, basicRequired
	}
	if peer.ServerID != r.PathValue("server") || !validRepositoryServer(peer.ServerID) {
		return access.Principal{}, release, forbiddenStorage
	}
	slot, err := s.acquire(map[string]int{peer.ServerID: maxInFlight})
	if err != nil {
		return access.Principal{}, release, err
	}
	agent := access.Agent(peer)
	return access.Principal{Machine: "restic", Agent: &agent}, func() {
		release()
		slot()
	}, nil
}

func validRepositoryServer(server string) bool {
	return filepath.IsLocal(server) && filepath.Base(server) == server && server != "."
}

// readPlaces are the places a request with a read token takes. A workspace can issue any number of tokens, so their
// reads share a limit; a server has its four, which no restore can take from its backup.
func readPlaces(method, token, workspace string) map[string]int {
	places := map[string]int{token: maxInFlight}
	if method == http.MethodGet {
		places["workspace "+workspace], places["hub"] = maxWorkspaceReads, maxReads
	}
	return places
}

// acquire takes a request's places, each with its limit, among those handled at once (S5-AUTH-3).
func (s *Storage) acquire(places map[string]int) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, limit := range places {
		if s.inFlight[key] >= limit {
			return nil, &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many requests", RetryAfter: time.Second}
		}
	}
	for key := range places {
		s.inFlight[key]++
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for key := range places {
			if s.inFlight[key]--; s.inFlight[key] == 0 {
				delete(s.inFlight, key)
			}
		}
	}, nil
}

func (s *Storage) repository(ctx context.Context) (repoStorage, error) {
	if read, ok := readScope(ctx); ok {
		return read.repo, nil
	}
	agent, _ := access.AgentFrom(ctx)
	repo, err := repoForAgent(ctx, s.db.Reader(), agent.WorkspaceID, agent.ServerID)
	if errors.Is(err, db.ErrNotFound) {
		err = s.db.Write(ctx, func(tx *db.Tx) error {
			refused, err := hubStorageRefused(ctx, tx, agent.WorkspaceID)
			if err != nil {
				return err
			}
			if refused {
				return hubStorageOff
			}
			if err := createRepo(ctx, tx, s.clock, agent.WorkspaceID, agent.ServerID, s.hub != nil); err != nil {
				return err
			}
			repo, err = repoForAgent(ctx, tx, agent.WorkspaceID, agent.ServerID)
			return err
		})
	}
	if repo.archived || errors.Is(err, db.ErrNotFound) {
		return repoStorage{}, forbiddenStorage
	}
	return repo, err
}

// refuseNewRepository refuses to start a repository in hub storage while it is off for the workspace. One that was
// initialized before stays usable (S14-HST-3).
func (s *Storage) refuseNewRepository(ctx context.Context, repo repoStorage) error {
	if repo.initializedMS != nil || repo.place.ownBucket() {
		return nil
	}
	refused, err := hubStorageRefused(ctx, s.db.Reader(), repo.workspace)
	if err == nil && refused {
		return hubStorageOff
	}
	return err
}

func (s *Storage) create(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Query().Get("create") != "true" {
		return storageBadRequest("create=true is required")
	}
	repo, err := s.repository(r.Context())
	if err != nil {
		return err
	}
	if err := s.refuseNewRepository(r.Context(), repo); err != nil {
		return err
	}
	objects, err := s.objects(r.Context(), repo.policyRepo)
	if err != nil {
		return s.failure(r.Context(), repo.policyRepo, err)
	}
	if err := objects.create(r.Context()); err != nil {
		return s.failure(r.Context(), repo.policyRepo, err)
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

func (s *Storage) object(r *http.Request) (objectRef, error) {
	kind, name := r.PathValue("type"), r.PathValue("name")
	switch kind {
	case "":
		return objectRef{name: "config"}, nil
	case "data", "keys", "locks", "snapshots", "index":
		if !hexName(name, 64) {
			return objectRef{}, storageBadRequest("invalid object name")
		}
		return objectRef{kind, name}, nil
	default:
		return objectRef{}, storageNotFound
	}
}

// objects resolves where a repository's files are (S14-HUB-3, S14-TGT-1, S14-MOV-2).
func (s *Storage) objects(ctx context.Context, repo policyRepo) (repoObjects, error) {
	disk := diskObjects{base: s.base, server: repo.server}
	switch {
	case repo.place.sftp:
		return s.sftpRepository(ctx, repo)
	case repo.place.ownBucket():
		return s.targetObjects(ctx, repo)
	case repo.place.onDisk():
		return disk, nil
	}
	bucket, err := s.hubObjects(repo)
	if err != nil {
		return nil, err
	}
	return layeredObjects{bucketObjects: bucket, disk: disk, moving: repo.place.moving}, nil
}

func storageUnavailable(retry time.Duration) *httpx.Error {
	return &httpx.Error{Status: http.StatusServiceUnavailable, Code: "storage_unavailable", Message: "backup storage is unavailable", RetryAfter: retry}
}

// failure turns a failed bucket request into 503 for restic to retry, with a log line (S14-STO-8).
func (s *Storage) failure(ctx context.Context, repo policyRepo, err error) error {
	var server *errSFTP
	if errors.As(err, &server) {
		return s.sftpFailure(ctx, repo, server)
	}
	var bucket *errBucket
	if !errors.As(err, &bucket) {
		return err
	}
	slog.WarnContext(ctx, "backup bucket request failed", "repo_id", repo.id, "op", bucket.op,
		"status", s3.StatusOf(bucket.err), "error", bucket.err)
	return storageUnavailable(5 * time.Second)
}

// emptySpool recreates the upload spool directory, empty and with mode 0700 (S14-STO-2).
func (s *Storage) emptySpool() error {
	if err := os.RemoveAll(s.spoolDir); err != nil {
		return err
	}
	return os.Mkdir(s.spoolDir, 0o700)
}

func hexName(name string, size int) bool {
	if len(name) != size {
		return false
	}
	for _, c := range []byte(name) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func storageBadRequest(message string) *httpx.Error {
	return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: message}
}

func (s *Storage) recordInitialization(ctx context.Context, repo repoStorage, mod time.Time) error {
	if repo.initializedMS != nil {
		return nil
	}
	agent, _ := access.AgentFrom(ctx)
	return s.db.Write(ctx, func(tx *db.Tx) error {
		return markRepoInitialized(ctx, tx, agent.WorkspaceID, repo.id, mod.UnixMilli())
	})
}
