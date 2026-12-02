package netcheck

import (
	"context"
	"net/http"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/health"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

// Register installs the status route, network health component, and probe job.
func (s *Service) Register(r *httpx.Router, authz *access.Service, h *health.Registry, j *jobs.Runner) error {
	if err := authz.RegisterAction(access.Action{Name: "netcheck.read", Policy: access.Admin}); err != nil {
		return err
	}
	if err := h.Register("network", s.Check); err != nil {
		return err
	}
	if err := j.Register(jobs.Job{
		Name: "netcheck", Schedule: jobs.Every(30 * time.Second), Timeout: 10 * time.Second,
		Run: func(ctx context.Context) error {
			_, err := s.probe(ctx)
			return err
		},
	}); err != nil {
		return err
	}
	r.Handle("GET /api/watchet/hub/netcheck", access.Admin, s.get)
	return nil
}

func (s *Service) get(w http.ResponseWriter, _ *http.Request) error {
	return httpx.JSON(w, http.StatusOK, s.Status())
}
