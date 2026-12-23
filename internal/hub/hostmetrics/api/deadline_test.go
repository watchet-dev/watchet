package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/hostmetrics"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func TestS3_API_9_DeadlineAndError(t *testing.T) {
	router := httpx.NewRouter(httpx.RouterDeps{})
	Routes{}.Register(router)
	covered := 0
	for _, route := range router.Routes() {
		if strings.Contains(route.Pattern, "/servers/{id}/metrics") {
			covered++
			if route.RequestDeadline != 5*time.Second {
				t.Errorf("%s deadline = %s", route.Pattern, route.RequestDeadline)
			}
		}
	}
	if covered != 3 {
		t.Fatalf("covered %d series routes", covered)
	}
	c := clock.Real()
	d, err := db.Open(t.Context(), db.Options{Path: filepath.Join(t.TempDir(), "watchet.db"), Clock: c, ReadConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close(context.WithoutCancel(t.Context()))
	reader := d.Reader().(*sql.DB)
	connection, err := reader.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	routes := Routes{Metrics: hostmetrics.New(d, c, nil), Clock: c}
	for _, read := range []httpx.Handler{routes.series, routes.disks, routes.temperatures} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		request := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
		err := read(httptest.NewRecorder(), request)
		cancel()
		var apiErr *httpx.Error
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusServiceUnavailable || apiErr.Code != "busy" {
			t.Fatalf("deadline response: %v", err)
		}
	}
}
