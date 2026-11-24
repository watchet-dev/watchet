package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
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
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"disk":{"ok":true,"detail":""}`) {
		t.Fatalf("registered route replied %d", w.Code)
	}
	a.Router.Freeze()
	defer func() {
		err, ok := recover().(error)
		if !ok || !strings.Contains(err.Error(), "frozen") {
			t.Fatal("late route registration was accepted")
		}
	}()
	a.Router.Handle("GET /late", access.Public, a.Health.Handle)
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
