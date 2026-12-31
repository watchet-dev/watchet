// Package docker observes containers through Docker's socket and cgroup v2.
package docker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
)

type Observation struct {
	State     string `json:"state"`
	Error     string `json:"error"`
	Truncated bool   `json:"truncated"`
}

type Container struct {
	Name     string   `json:"name"`
	Image    string   `json:"image"`
	State    string   `json:"state"`
	CPU      *float64 `json:"cpu"`
	MemUsed  *uint64  `json:"mem_used"`
	MemLimit *uint64  `json:"mem_limit"`
}

type entry struct {
	ID    string `json:"Id"`
	Names []string
	Image string
	State string
	name  string
}

type Client struct {
	root      fs.FS
	transport *http.Transport
	clock     clock.Clock
	log       *slog.Logger
	previous  map[string]usage
	// running tells for every container of the last list whether it ran; changed names the ones that stopped or started
	// since, the newest first (S3-DOC-4).
	running map[string]bool
	changed []string
}

func New(root fs.FS, socket string, c clock.Clock, log *slog.Logger) *Client {
	if socket == "" {
		socket = "/var/run/docker.sock"
	}
	if log == nil {
		log = slog.Default()
	}
	transport := &http.Transport{
		DisableKeepAlives:  true,
		DisableCompression: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}
	return &Client{root: root, transport: transport, clock: c, log: log}
}

// Read observes the newest container list. The agent sampler calls it serially.
func (c *Client) Read(ctx context.Context, onlineCores int) (Observation, []Container) {
	entries, err := c.list(ctx)
	if err != nil {
		return Observation{State: "unavailable", Error: errorText(err)}, nil
	}
	entries = slices.DeleteFunc(entries, func(item entry) bool {
		if !knownState(item.State) {
			c.log.Debug("ignored Docker container with unknown state")
			return true
		}
		return len(item.Names) == 0 || strings.TrimPrefix(item.Names[0], "/") == ""
	})
	for i := range entries {
		entries[i].name = strings.TrimPrefix(entries[i].Names[0], "/")
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return strings.Compare(a.name, b.name) })
	c.noteChanges(entries)
	rank := make(map[string]int, len(c.changed))
	for i, name := range c.changed {
		rank[name] = i - len(c.changed)
	}
	order := func(item entry) int {
		if place, changed := rank[item.name]; changed {
			return place
		}
		if item.State == "running" {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(order(a), order(b)) })

	const limit = 50
	result := make([]Container, 0, min(limit, len(entries)))
	seen := make(map[string]bool, cap(result))
	nextUsage := make(map[string]usage, cap(result))
	now := c.clock.Now()
	observation := Observation{State: "ok", Truncated: len(entries) > limit}
	for _, item := range entries {
		if len(result) == limit {
			break
		}
		name := cutUTF8(item.name, 128)
		if seen[name] {
			observation.Truncated = true
			continue
		}
		seen[name] = true
		container := Container{Name: name, Image: cutUTF8(item.Image, 256), State: item.State}
		if item.State == "running" {
			c.cgroup(item.ID, now, max(1, onlineCores), nextUsage, &container)
		}
		result = append(result, container)
	}
	c.previous = nextUsage
	return observation, result
}

// maxChanged bounds the containers listed first because they stopped or started: the others need their places too.
const maxChanged = 10

// noteChanges compares the sorted list with the last one. Without it a container that stops behind the limit of the
// list would just vanish from it, and the hub would go on showing it as running.
func (c *Client) noteChanges(entries []entry) {
	running := make(map[string]bool, len(entries))
	var changed []string
	for _, item := range entries {
		if _, twice := running[item.name]; twice {
			continue
		}
		running[item.name] = item.State == "running"
		if before, known := c.running[item.name]; known && before != running[item.name] {
			changed = append(changed, item.name)
		}
	}
	for _, name := range c.changed {
		if _, exists := running[name]; exists && !slices.Contains(changed, name) {
			changed = append(changed, name)
		}
	}
	c.running, c.changed = running, changed[:min(len(changed), maxChanged)]
}

func knownState(state string) bool {
	switch state {
	case "created", "running", "paused", "restarting", "removing", "exited", "dead":
		return true
	default:
		return false
	}
}

func cutUTF8(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	for !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit]
}

const maxResponse = 4 << 20

var errBadResponse = errors.New("invalid Docker list response")

func (c *Client) list(ctx context.Context) ([]entry, error) {
	bounded, cancel := clock.WithTimeout(ctx, c.clock, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(bounded, http.MethodGet, "http://docker/containers/json?all=1", nil)
	if err != nil {
		return nil, err
	}
	res, err := c.transport.RoundTrip(req)
	if err != nil {
		if bounded.Err() != nil {
			return nil, bounded.Err()
		}
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > maxResponse {
		return nil, errBadResponse
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		if bounded.Err() != nil {
			return nil, bounded.Err()
		}
		return nil, err
	}
	var entries []entry
	if len(raw) > maxResponse || json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil, errBadResponse
	}
	return entries, nil
}

func errorText(err error) string {
	var network net.Error
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "docker: socket not found"
	case errors.Is(err, fs.ErrPermission):
		return "docker: permission denied"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return "docker: timeout"
	default:
		return "docker: bad response"
	}
}
