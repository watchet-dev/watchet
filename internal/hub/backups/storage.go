package backups

import (
	"context"
	"errors"
	"fmt"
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
)

const (
	resticPrefix    = "/api/watchet/restic/{server}"
	maxObjectBytes  = 128 << 20
	copyBufferBytes = 256 << 10
	storageDeadline = 15 * time.Minute
	maxInFlight     = 4
)

var (
	objectDirectories = []string{"data", "keys", "locks", "snapshots", "index"}
	basicRequired     = &httpx.Error{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required", Authenticate: `Basic realm="watchet"`}
	forbiddenStorage  = &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "access denied"}
	storageNotFound   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
)

// Storage serves the restic REST protocol over repositories kept on the hub disk.
type Storage struct {
	root, trash string
	db          *db.DB
	clock       clock.Clock
	gateway     *gateway.Gateway
	policy      *storagePolicy
	metrics     storageMetrics
	mu          sync.Mutex
	inFlight    map[string]int
}

type repoStorage struct {
	policyRepo
	initializedMS *int64
	archived      bool
}

func NewStorage(dir string, d *db.DB, c clock.Clock, gate *gateway.Gateway) *Storage {
	return &Storage{
		root: filepath.Join(dir, "restic"), trash: filepath.Join(dir, "restic-trash"), db: d, clock: c, gateway: gate,
		inFlight: make(map[string]int),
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
		tmp := filepath.Join(s.root, repo.Name(), ".tmp")
		info, err := os.Lstat(tmp)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return errors.New("repository upload directory is not a directory")
		}
		items, err := os.ReadDir(tmp)
		if err != nil {
			return err
		}
		for _, item := range items {
			if err := os.RemoveAll(filepath.Join(tmp, item.Name())); err != nil {
				return err
			}
		}
	}
	if s.policy != nil {
		return s.policy.start(ctx)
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
	slot, err := s.acquire(peer.ServerID)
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

func (s *Storage) acquire(key string) (func(), error) {
	s.mu.Lock()
	if s.inFlight[key] >= maxInFlight {
		s.mu.Unlock()
		return nil, &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: "too many requests", RetryAfter: time.Second}
	}
	s.inFlight[key]++
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.inFlight[key]--
		if s.inFlight[key] == 0 {
			delete(s.inFlight, key)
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
			if err := createRepo(ctx, tx, s.clock, agent.WorkspaceID, agent.ServerID); err != nil {
				return err
			}
			var err error
			repo, err = repoForAgent(ctx, tx, agent.WorkspaceID, agent.ServerID)
			return err
		})
	}
	if repo.archived || errors.Is(err, db.ErrNotFound) {
		return repoStorage{}, forbiddenStorage
	}
	return repo, err
}

func (s *Storage) create(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Query().Get("create") != "true" {
		return storageBadRequest("create=true is required")
	}
	if _, err := s.repository(r.Context()); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := repoDirectory(r)
	for _, kind := range append([]string{".tmp"}, objectDirectories...) {
		if err := root.MkdirAll(filepath.Join(dir, kind), 0o700); err != nil {
			return err
		}
	}
	for i := range 256 {
		if err := root.MkdirAll(filepath.Join(dir, "data", fmt.Sprintf("%02x", i)), 0o700); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

func repoDirectory(r *http.Request) string {
	return r.PathValue("server")
}

func (s *Storage) object(r *http.Request) (string, string, error) {
	dir := repoDirectory(r)
	kind, name := r.PathValue("type"), r.PathValue("name")
	switch kind {
	case "":
		return filepath.Join(dir, "config"), "config", nil
	case "data", "keys", "locks", "snapshots", "index":
		if !hexName(name, 64) {
			return "", "", storageBadRequest("invalid object name")
		}
		if kind == "data" {
			return filepath.Join(dir, kind, name[:2], name), name, nil
		}
		return filepath.Join(dir, kind, name), name, nil
	default:
		return "", "", storageNotFound
	}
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
