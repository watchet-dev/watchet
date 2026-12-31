package heartbeats

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

var tokenEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newToken returns a ping token of 160 random bits as 32 characters [a-z2-7], its hash and its sealed form
// (S10-HB-2).
func (s *Service) newToken(id string) (string, []byte, string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, "", err
	}
	token := strings.ToLower(tokenEncoding.EncodeToString(raw))
	hash := sha256.Sum256([]byte(token))
	sealed, err := s.keys.Seal(tokenTable, tokenColumn, id, []byte(token))
	return token, hash[:], sealed, err
}

// View is a heartbeat as the workspace API returns it (S10-API-1).
type View struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Schedule
	Status         string              `json:"status"`
	StatusSinceMS  int64               `json:"status_since_ms"`
	Paused         bool                `json:"paused"`
	MutedUntilMS   *int64              `json:"muted_until_ms"`
	GroupID        *string             `json:"group_id"`
	PingURL        *string             `json:"ping_url"`
	LastPingMS     *int64              `json:"last_ping_ms"`
	LastPingKind   *string             `json:"last_ping_kind"`
	LastDurationMS *int64              `json:"last_duration_ms"`
	RunStartedMS   *int64              `json:"run_started_ms"`
	NextDueMS      *int64              `json:"next_due_ms"`
	DeadlineMS     *int64              `json:"deadline_ms"`
	Uptime         map[string]*float64 `json:"uptime"`
	Created        int64               `json:"created"`
	Updated        int64               `json:"updated"`
}

var uptimeWindows = map[string]time.Duration{"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}

// views renders heartbeats with the uptime of the named windows; the ping URL only for showURL (S10-HB-4).
func (s *Service) views(ctx context.Context, q db.Querier, items []Heartbeat, showURL bool, names ...string) ([]View, error) {
	now := s.clock.Now().UnixMilli()
	from := int64(math.MaxInt64)
	ids := make([]string, len(items))
	for i, h := range items {
		ids[i] = h.ID
	}
	for _, name := range names {
		from = min(from, now-uptimeWindows[name].Milliseconds())
	}
	logs, err := statusLogs(ctx, q, ids, from)
	if err != nil {
		return nil, err
	}
	covers := make(map[string]windows.Cover)
	for _, h := range items {
		if _, ok := covers[h.WorkspaceID]; ok {
			continue
		}
		if covers[h.WorkspaceID], err = windows.CoverOf(ctx, q, h.WorkspaceID, windows.Heartbeat, from, now); err != nil {
			return nil, err
		}
	}
	out := make([]View, len(items))
	for i, h := range items {
		covered := covers[h.WorkspaceID].For(h.ID)
		v := View{
			ID: h.ID, Name: h.Name, Schedule: h.Schedule, Status: h.Status, StatusSinceMS: h.StatusSinceMS,
			Paused: h.Status == statusPaused, MutedUntilMS: h.MutedUntilMS, GroupID: h.GroupID, LastPingMS: h.LastPingMS,
			LastDurationMS: h.LastDurationMS, RunStartedMS: h.RunStartedMS, NextDueMS: nextDue(h),
			DeadlineMS: h.DeadlineMS, Uptime: make(map[string]*float64, len(names)), Created: h.Created, Updated: h.Updated,
		}
		if h.LastPingKind != "" {
			kind := h.LastPingKind
			v.LastPingKind = &kind
		}
		for _, name := range names {
			v.Uptime[name] = uptime(logs[h.ID], now-uptimeWindows[name].Milliseconds(), now, covered)
		}
		if showURL {
			token, err := s.keys.Open(tokenTable, tokenColumn, h.ID, h.token)
			if err != nil {
				return nil, err
			}
			url := strings.TrimRight(s.origin(), "/") + "/ping/" + string(token)
			v.PingURL = &url
		}
		out[i] = v
	}
	return out, nil
}

// List returns a page of a workspace's heartbeats by name with their 30-day uptime.
func (s *Service) List(ctx context.Context, ws, afterName, afterID string, limit int, showURL bool) ([]View, error) {
	q := s.db.Reader()
	items, err := listHeartbeats(ctx, q, ws, afterName, afterID, limit)
	if err != nil {
		return nil, err
	}
	return s.views(ctx, q, items, showURL, "30d")
}

// Get returns one heartbeat with its 24-hour, 7-day and 30-day uptime.
func (s *Service) Get(ctx context.Context, q db.Querier, ws, id string, showURL bool) (View, error) {
	h, err := readHeartbeat(ctx, q, ws, id)
	if err != nil {
		return View{}, err
	}
	out, err := s.views(ctx, q, []Heartbeat{h}, showURL, "24h", "7d", "30d")
	if err != nil {
		return View{}, err
	}
	return out[0], nil
}

// Pings returns a page of a heartbeat's ping log, newest first.
func (s *Service) Pings(ctx context.Context, ws, id string, beforeTS, beforeID int64, limit int) ([]Ping, error) {
	q := s.db.Reader()
	if found, err := exists(ctx, q, ws, id); err != nil || !found {
		return nil, errors.Join(err, notFoundIf(!found))
	}
	return listPings(ctx, q, id, beforeTS, beforeID, limit)
}

func notFoundIf(missing bool) error {
	if missing {
		return db.ErrNotFound
	}
	return nil
}

type auditMeta struct {
	Name   string   `json:"name"`
	Fields []string `json:"fields,omitempty"`
}

func audit(ctx context.Context, tx *db.Tx, ws, actor, action string, h Heartbeat, fields []string) error {
	return access.Audit(ctx, tx, access.Entry{
		Actor: actor, Action: action, WorkspaceID: &ws, TargetType: sourceType, TargetID: h.ID,
		Meta: auditMeta{Name: h.Name, Fields: fields},
	})
}

// Create validates and stores a heartbeat within the workspace quota (S10-HB-1, S10-API-3). A repeated request
// returns the heartbeat it already made (S0-HTTP-20).
func (s *Service) Create(ctx context.Context, tx *db.Tx, limits *quota.Service, ws, actor string, input Fields) (string, error) {
	rid, err := httpx.TakeRID(input)
	if err != nil {
		return "", err
	}
	if rid != nil {
		if id, err := heartbeatByRID(ctx, tx, ws, *rid); !errors.Is(err, db.ErrNotFound) {
			return id, err
		}
	}
	now := tx.Now()
	h, _, err := validate(input, Heartbeat{}, true, now)
	if err != nil {
		return "", err
	}
	if h.GroupID, _, err = groups.Take(ctx, tx, ws, input); err != nil {
		return "", err
	}
	count, err := countHeartbeats(ctx, tx, ws)
	if err != nil {
		return "", err
	}
	if err := limits.Check(ctx, tx, ws, QuotaColumn, count); err != nil {
		return "", err
	}
	h.ID, h.WorkspaceID, h.rid = db.NewID(s.clock), ws, rid
	_, hash, sealed, err := s.newToken(h.ID)
	if err != nil {
		return "", err
	}
	h.token = sealed
	ms := now.UnixMilli()
	h.Status, h.StatusSinceMS, h.AnchorMS, h.Created, h.Updated = statusNew, ms, ms, ms, ms
	if err := insertHeartbeat(ctx, tx, h, hash); err != nil {
		return "", err
	}
	if err := appendStatus(ctx, tx, h.ID, h.Status, ms); err != nil {
		return "", err
	}
	return h.ID, audit(ctx, tx, ws, actor, "heartbeat.create", h, nil)
}

// Patch applies a configuration change; a new schedule or grace restarts the deadline from now (S10-ST-2).
func (s *Service) Patch(ctx context.Context, tx *db.Tx, ws, actor, id string, input Fields) error {
	before, err := readHeartbeat(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	h, fields, err := validate(input, before, false, tx.Now())
	if err != nil {
		return err
	}
	if group, present, err := groups.Take(ctx, tx, ws, input); err != nil {
		return err
	} else if present {
		h.GroupID = group
	}
	if scheduleChanged(before.Schedule, h.Schedule) {
		rearm(&h, tx.Now().UnixMilli(), false)
	}
	if err := s.commit(ctx, tx, h, change{}); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, "heartbeat.update", h, fields)
}

// Delete resolves the heartbeat's incidents and removes it with its log (S10-AL-2).
func (s *Service) Delete(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	h, err := readHeartbeat(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if err := s.engine.ResolveAll(ctx, tx, sourceType, id, "deleted"); err != nil {
		return err
	}
	if err := deleteHeartbeat(ctx, tx, ws, id); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, "heartbeat.delete", h, nil)
}

// SetPaused pauses or resumes a heartbeat; repeating either changes nothing (S10-ST-5).
func (s *Service) SetPaused(ctx context.Context, tx *db.Tx, ws, actor, id string, paused bool) error {
	h, err := readHeartbeat(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	action := "heartbeat.resume"
	changed := false
	if paused {
		action = "heartbeat.pause"
		if changed = pause(&h, now); changed {
			if err := s.engine.ResolveAll(ctx, tx, sourceType, id, "paused"); err != nil {
				return err
			}
		}
	} else {
		changed = resume(&h, now)
	}
	if !changed {
		return nil
	}
	if err := s.commit(ctx, tx, h, change{logged: true}); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, action, h, nil)
}

// Regenerate replaces the ping token; the old one is refused from the commit on (S10-HB-3).
func (s *Service) Regenerate(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	h, err := readHeartbeat(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	_, hash, sealed, err := s.newToken(id)
	if err != nil {
		return err
	}
	if err := setToken(ctx, tx, ws, id, hash, sealed, tx.Now().UnixMilli()); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, "heartbeat.regenerate", h, nil)
}
