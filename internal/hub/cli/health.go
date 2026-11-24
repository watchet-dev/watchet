package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

func (c command) healthcheck(ctx context.Context) error {
	_, port, err := net.SplitHostPort(c.cfg.HTTP)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/api/watchet/health", nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	reply, err := client.Do(req)
	if err != nil {
		return errors.New("hub healthcheck request failed")
	}
	defer func() { _ = reply.Body.Close() }()
	var health struct {
		OK bool `json:"ok"`
	}
	decoder := json.NewDecoder(io.LimitReader(reply.Body, 64<<10))
	if reply.StatusCode != http.StatusOK || decoder.Decode(&health) != nil || !health.OK {
		return errors.New("hub is unhealthy")
	}
	return nil
}
