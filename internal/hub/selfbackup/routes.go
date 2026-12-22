package selfbackup

import (
	"errors"
	"net/http"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// CreateTimeout bounds one backup, scheduled or asked for over HTTP: packing a large database takes minutes
// (S0-BAK-11).
const CreateTimeout = 10 * time.Minute

// Register mounts metadata and create routes. Archives stay local.
func (s *Service) Register(r *httpx.Router) {
	r.Handle("GET /api/watchet/self-backups", access.Admin, s.listRoute)
	r.Handle("POST /api/watchet/self-backups", access.Admin, s.createRoute, httpx.Deadline(CreateTimeout),
		httpx.LongWrite(CreateTimeout+5*time.Second))
}

func (s *Service) listRoute(w http.ResponseWriter, _ *http.Request) error {
	items, err := s.List()
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, struct {
		Items []Info `json:"items"`
	}{items})
}

func (s *Service) createRoute(w http.ResponseWriter, r *http.Request) error {
	info, err := s.Create(r.Context(), "api")
	switch {
	case errors.Is(err, ErrRunning):
		return &httpx.Error{Status: 409, Code: "backup_running", Message: "backup already running"}
	case errors.Is(err, db.ErrDiskLow):
		return &httpx.Error{Status: 503, Code: "disk_low", Message: "free disk space is low"}
	case errors.Is(err, ErrTooLarge):
		return &httpx.Error{Status: 409, Code: "backup_too_large", Message: "the database is larger than a restore accepts"}
	case err != nil:
		return err
	}
	return httpx.JSON(w, 201, info)
}
