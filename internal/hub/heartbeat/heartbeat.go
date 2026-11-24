// Package heartbeat sends the configured dead-man's switch request.
package heartbeat

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/version"
)

// Service owns the heartbeat client and rate-limited warning state.
type Service struct {
	client        *http.Client
	address, host string
	healthy       func() bool
	clock         clock.Clock
	log           *slog.Logger
	warnAfter     time.Time
}

// New constructs the client. A nil transport uses the standard transport.
func New(address string, c clock.Clock, log *slog.Logger, healthy func() bool, transport http.RoundTripper) *Service {
	u, _ := url.Parse(address)
	return &Service{address: address, host: u.Host, healthy: healthy, clock: c, log: log, client: &http.Client{
		Transport: transport, Timeout: 10 * time.Second,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			r.Header.Del("Referer")
			if len(via) > 3 || r.URL.User != nil || (r.URL.Scheme != "https" && r.URL.Scheme != u.Scheme) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}}
}

// Run sends one request when the hub is healthy. The scheduler serializes runs.
func (s *Service) Run(ctx context.Context) error {
	if !s.healthy() {
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.address, nil)
	if err == nil {
		request.Header.Set("User-Agent", "watchet/"+version.Version)
		response, requestErr := s.client.Do(request)
		if requestErr == nil {
			_, _ = io.CopyN(io.Discard, response.Body, 4096)
			_ = response.Body.Close()
			if response.StatusCode >= 200 && response.StatusCode < 300 {
				return nil
			}
		}
	}
	now := s.clock.Now()
	if !now.Before(s.warnAfter) {
		s.warnAfter = now.Add(10 * time.Minute)
		s.log.WarnContext(ctx, "heartbeat failed", "host", s.host)
	}
	return nil
}
