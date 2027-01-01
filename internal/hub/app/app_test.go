package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

type testModule struct {
	name   string
	events *[]string
	stop   func(context.Context) error
	start  func() error
}

func (m testModule) Name() string { return m.name }
func (m testModule) Register(_ *App, _ *httpx.Router) error {
	*m.events = append(*m.events, "register "+m.name)
	return nil
}

func (m testModule) Start(context.Context) error {
	*m.events = append(*m.events, "start "+m.name)
	if m.start != nil {
		return m.start()
	}
	return nil
}

func (m testModule) Stop(ctx context.Context) error {
	*m.events = append(*m.events, "stop "+m.name)
	if m.stop != nil {
		return m.stop(ctx)
	}
	return nil
}

func TestS0_RUN_1_S0_RUN_2_ModuleOrder(t *testing.T) {
	for _, fail := range []bool{false, true} {
		var events []string
		r := httpx.NewRouter(httpx.RouterDeps{})
		a := &App{Clock: clock.NewFake(time.Unix(0, 0))}
		a.Router = r
		first := testModule{name: "one", events: &events, start: func() error {
			if !r.Frozen() {
				return errors.New("routes were not frozen before start")
			}
			if fail {
				return errors.New("fixture")
			}
			return nil
		}}
		modules := []Module{testModule{name: "zero", events: &events}, first, testModule{name: "two", events: &events}}
		err := a.startModules(t.Context(), modules)
		want := []string{"register zero", "register one", "register two", "start zero", "start one"}
		if fail {
			want = append(want, "stop zero")
		} else {
			want = append(want, "start two", "stop two", "stop one", "stop zero")
			if stopErr := a.stopModules(t.Context()); stopErr != nil {
				t.Fatal(stopErr)
			}
		}
		if (err != nil) != fail || !slices.Equal(events, want) {
			t.Fatalf("events: %q, error: %v", events, err)
		}
	}
}

func TestS0_RUN_2_RegisteredHealthRoute(t *testing.T) {
	a := &App{
		Clock: clock.NewFake(time.Unix(0, 0)),
		Log:   slog.New(slog.DiscardHandler),
	}
	a.Router = httpx.NewRouter(httpx.RouterDeps{})
	a.Jobs = jobs.NewRunner(a.Clock, a.Log)
	a.Health = health.New(a.Clock, nil, "test")
	module := &healthModule{}
	if err := module.Register(a, a.Router); err != nil {
		t.Fatal(err)
	}
	server := httpx.NewServer("localhost:8090", a.Router)
	w := httptest.NewRecorder()
	server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/watchet/health", nil))
	if w.Code != http.StatusOK || w.Body.String() != "{\"ok\":true}\n" {
		t.Fatalf("registered route replied %d %s", w.Code, w.Body)
	}
	if disk, ok := a.Health.Snapshot().Components["disk"]; !ok || !disk.OK {
		t.Fatal("disk component not registered")
	}
	a.Router.Freeze()
	defer func() {
		err, ok := recover().(error)
		if !ok || !strings.Contains(err.Error(), "frozen") {
			t.Fatal("late route registration was accepted")
		}
	}()
	a.Router.Handle("GET /late", access.Public, a.Health.Handler(signedInAdmin))
}

func TestS0_RUN_7_ReportsModuleThatExceedsBudget(t *testing.T) {
	f := clock.NewFake(time.Unix(0, 0))
	var events []string
	moduleEntered, releaseModule := make(chan struct{}), make(chan struct{})
	defer close(releaseModule)
	a := &App{Clock: f, startedModules: []Module{testModule{name: "blocked", events: &events, stop: func(context.Context) error {
		close(moduleEntered)
		<-releaseModule
		return nil
	}}}}
	ctx, cancel := clock.WithTimeout(t.Context(), f, 9*time.Second)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- a.stopModules(ctx) }()
	<-moduleEntered
	f.Advance(9 * time.Second)
	select {
	case err := <-stopped:
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "blocked") {
			t.Fatalf("shutdown error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("the blocked module exceeded its shutdown budget")
	}
}

func TestS0_CFG_1_RestartWithRelativeDataDir(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("data #1", 0o700); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig([]string{"--dir", "data #1"}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		a, err := StartInProcess(t.Context(), cfg, clock.Real(), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.StopInProcess(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

// slowMigration lets time pass on the hub's clock while the database migrates.
type slowMigration struct {
	clock *clock.Fake
	seen  bool
}

func (s *slowMigration) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte("migrating the database")) {
		s.seen = true
		s.clock.Advance(time.Hour)
		time.Sleep(50 * time.Millisecond) // a limit that ran out ends its context in another goroutine
	}
	return len(line), nil
}

func TestS0_RUN_3_SlowMigrationIsNotCut(t *testing.T) {
	cfg, err := LoadConfig([]string{"--dir", t.TempDir()}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	log := &slowMigration{clock: clock.NewFake(time.Now())}
	a, err := StartInProcess(t.Context(), cfg, log.clock, log)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.StopInProcess(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !log.seen {
		t.Fatal("the migration was not logged")
	}
}

func TestS0_BAK_2_LeftoversOfAKilledHubAreRemoved(t *testing.T) {
	dir := t.TempDir()
	cfg, err := LoadConfig([]string{"--dir", dir}, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	mine := []string{"backups/.backup-123/.watchet.db.tmp", ".restore-123/watchet.db", ".pre-1.0.0-from-v3.db.tmp", ".encryption-key-123"}
	others := []string{"backups/notes", "backups/.backup", "pre-1.0.0-from-v3-20260101T000000Z.db", "pre-restore-20260102T000000Z.db", ".restore"}
	for _, name := range slices.Concat(mine, others) {
		path := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte("x"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	a, err := StartInProcess(t.Context(), cfg, clock.Real(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.StopInProcess(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, name := range mine {
		if _, err := os.Lstat(filepath.Join(dir, strings.Split(name, "/.watchet")[0])); !os.IsNotExist(err) {
			t.Errorf("%s stayed: %v", name, err)
		}
	}
	for _, name := range others {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type restoreModule struct {
	testModule
	hooks *[]string
}

func (m restoreModule) Register(a *App, r *httpx.Router) error {
	if err := m.testModule.Register(a, r); err != nil {
		return err
	}
	return a.SelfBackup.OnRestore(func(context.Context, *db.Tx, io.Writer) error {
		*m.hooks = append(*m.hooks, m.name)
		return nil
	})
}

func TestRestoreHooksRegisterWithoutStartingModules(t *testing.T) {
	var events, called []string
	c := clock.NewFake(time.Unix(0, 0))
	a := NewForRestore(Config{}, nil, c, io.Discard)
	for _, name := range []string{"first", "second"} {
		a.modules = append(a.modules, restoreModule{testModule{name: name, events: &events}, &called})
	}
	hooks := a.RestoreHooks()
	if len(hooks) < 3 {
		t.Fatalf("restore hooks = %d, want the platform hook and the two test hooks", len(hooks))
	}
	// The platform hook (S1-MNT-6) needs a real transaction; it has its own test in maintenance.
	for _, hook := range hooks[len(hooks)-2:] {
		if err := hook(t.Context(), nil, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(events, []string{"register first", "register second"}) ||
		!slices.Equal(called, []string{"first", "second"}) {
		t.Fatalf("events %v, hooks %v", events, called)
	}
}
