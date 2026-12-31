package status

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/windows"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// The states of an object a visitor may see (S21-BLK-3).
const (
	Up       = "up"
	Degraded = "degraded"
	Down     = "down"
	Paused   = "paused"
	Unknown  = "unknown"

	// inMaintenance is the state of a page on which only objects under maintenance have trouble.
	inMaintenance = "maintenance"
)

const (
	// UptimeDays and HistoryDays are how far back the blocks look (S21-BLK-3, S21-BLK-4).
	UptimeDays  = 90
	HistoryDays = 30

	snapshotTTL    = time.Minute
	buildTimeout   = 20 * time.Second
	incidentWindow = 30 * 24 * time.Hour
	maxIncidents   = 100
	windowsAhead   = 14 * 24 * time.Hour
)

// Facts is what a page tells about one object. A source fills the fields of its kind and nothing else reaches a
// visitor (S21-PUB-2): never an address, a host, a header, a DNS record or the text of an error.
type Facts struct {
	State  string             `json:"state,omitempty"`
	Uptime *float64           `json:"uptime,omitempty"` // percent of the last 90 days
	Days   []Day              `json:"days,omitempty"`
	Load   map[string][]Point `json:"load,omitempty"` // by metric, in percent
}

// Day is one bar of a block.
type Day struct {
	Day          string   `json:"day"`
	Uptime       *float64 `json:"uptime,omitempty"`
	MaintenanceS int64    `json:"maintenance_s,omitempty"`
	Events       *int64   `json:"events,omitempty"` // of an error project
	Backup       string   `json:"backup,omitempty"` // ok or failed
}

// Point is one value of a server's history.
type Point struct {
	TSMS  int64   `json:"ts_ms"`
	Value float64 `json:"value"`
}

// Source gives a page the objects of one kind; the package that owns their table provides it. Facts are read for the
// ids a page shows, in its time zone.
type Source struct {
	List  windows.Lister
	Facts func(ctx context.Context, ws string, ids []string, loc *time.Location) (map[string]Facts, error)
}

// Block is an object as a visitor sees it.
type Block struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Maintenance bool   `json:"maintenance,omitempty"`
	Facts
}

// Incident is a time an object of the page was down or degraded (S21-INC-1).
type Incident struct {
	Object   string          `json:"object"`
	State    string          `json:"state"`
	StartMS  int64           `json:"start_ms"`
	EndMS    *int64          `json:"end_ms"`
	Messages []PublicMessage `json:"messages"`
}

// PublicMessage is what the team wrote about an incident.
type PublicMessage struct {
	AtMS int64  `json:"at_ms"`
	Text string `json:"text"`
}

// Maintenance is a running or planned window that covers objects of the page (S21-WIN-1).
type Maintenance struct {
	StartMS int64    `json:"start_ms"`
	EndMS   int64    `json:"end_ms"`
	Text    string   `json:"text"`
	Objects []string `json:"objects"`
}

// View is the whole answer a visitor gets.
type View struct {
	Slug        string        `json:"slug"` // so that an address with another name can be corrected
	Title       string        `json:"title"`
	Intro       string        `json:"intro"`
	Lang        string        `json:"lang"`
	TimeZone    string        `json:"time_zone"`
	State       string        `json:"state"`
	BuiltMS     int64         `json:"built_ms"`
	Blocks      []Block       `json:"blocks"`
	Incidents   []Incident    `json:"incidents,omitzero"` // nil when the page hides them (S21-INC-3)
	Maintenance []Maintenance `json:"maintenance"`
}

// Snapshot is a page's encoded answer as of a moment.
type Snapshot struct {
	Body, Gzip []byte
	ETag       string
}

// entry is a public page in memory with its last snapshot.
type entry struct {
	page Page
	mu   sync.Mutex // held while a snapshot is built
	// tried is when the last build began: a page whose build fails is not built again and again for its visitors.
	tried time.Time
	last  atomic.Pointer[Snapshot]
}

var errUnavailable = &httpx.Error{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "the page cannot be shown now"}

// Start loads the pages visitors may open.
func (s *Service) Start(ctx context.Context) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		spaces, err := publicWorkspaces(ctx, tx)
		if err != nil {
			return err
		}
		for _, ws := range spaces {
			if err := s.changed(ctx, tx, ws); err != nil {
				return err
			}
		}
		return nil
	})
}

// WorkspaceChanged takes the pages of a workspace that is no longer active away, and brings them back
// (a workspaces status hook, S21-PUB-1).
func (s *Service) WorkspaceChanged(ctx context.Context, tx *db.Tx, ws workspaces.Workspace, _, _ workspaces.Status) error {
	return s.changed(ctx, tx, ws.ID)
}

// changed replaces the workspace's public pages in memory once the change is committed, so what was turned off or
// taken away is gone at once (S21-PUB-3).
func (s *Service) changed(ctx context.Context, tx *db.Tx, ws string) error {
	pages, err := publicPages(ctx, tx, ws)
	if err != nil {
		return err
	}
	for n := range pages {
		if pages[n].Items, err = pageItems(ctx, tx, pages[n].ID); err != nil {
			return err
		}
	}
	// Callbacks of two changes may run in either order; the number tells which was committed last.
	s.mu.Lock()
	s.changes++
	change := s.changes
	s.mu.Unlock()
	tx.AfterCommit(func() { s.install(ws, change, pages) })
	return nil
}

func (s *Service) install(ws string, change int64, pages []Page) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.applied[ws] > change {
		return
	}
	s.applied[ws] = change
	for code, e := range s.public {
		if e.page.workspace == ws {
			delete(s.public, code)
		}
	}
	for _, p := range pages {
		s.public[p.Code] = &entry{page: p}
	}
}

func (s *Service) find(code string) *entry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.public[code]
}

// Indexed reports whether search engines may list the page; false for an unknown one (S21-PUB-4).
func (s *Service) Indexed(code string) bool {
	e := s.find(code)
	return e != nil && e.page.Indexed
}

// IndexedAt is Indexed for the page's own address, <code>/<slug>: a page opens under any name, and search engines must
// not list it under one somebody made up.
func (s *Service) IndexedAt(address string) bool {
	code, slug, _ := strings.Cut(strings.TrimSuffix(address, "/"), "/")
	e := s.find(code)
	return e != nil && e.page.Indexed && e.page.Slug == slug
}

// Snapshot returns what a visitor of the code gets, built at most once a minute (S21-PUB-3).
func (s *Service) Snapshot(ctx context.Context, code string) (*Snapshot, error) {
	e := s.find(code)
	if e == nil {
		return nil, db.ErrNotFound
	}
	last := e.last.Load()
	if last == nil {
		e.mu.Lock()
	} else if !e.mu.TryLock() {
		return last, nil
	}
	defer e.mu.Unlock()
	if e.tried.IsZero() || s.clock.Now().Sub(e.tried) >= snapshotTTL {
		s.renew(ctx, e)
	}
	if last = e.last.Load(); last == nil {
		return nil, errUnavailable
	}
	return last, nil
}

// renew builds the snapshot of a page whose lock is held; the time to wait for a free place does not count as a try.
func (s *Service) renew(ctx context.Context, e *entry) {
	select {
	case s.building <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-s.building }()
	e.tried = s.clock.Now()
	// A visitor who leaves must not stop the build the others wait for.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), buildTimeout)
	defer cancel()
	built, err := s.build(ctx, e.page)
	if err != nil {
		slog.WarnContext(ctx, "status page was not built", "page", e.page.ID, "error", err)
		return
	}
	e.last.Store(built)
}

func (s *Service) build(ctx context.Context, p Page) (*Snapshot, error) {
	loc, err := time.LoadLocation(p.TimeZone)
	if err != nil {
		return nil, err
	}
	q := s.db.Reader()
	names, err := s.names(ctx, q, p.workspace)
	if err != nil {
		return nil, err
	}
	shown := make(shownItems)
	items := known(names, p.Items)
	for _, item := range items {
		shown[windows.Object{Type: item.Kind, ID: item.ID}] = cmp.Or(item.PublicName, item.Name)
	}
	view := View{Slug: p.Slug, Title: p.Title, Intro: p.Intro, Lang: p.Lang, TimeZone: p.TimeZone, BuiltMS: s.clock.Now().UnixMilli()}
	var covered map[windows.Object]bool
	if view.Maintenance, covered, err = s.maintenance(ctx, q, p.workspace, shown); err != nil {
		return nil, err
	}
	if view.Blocks, err = s.blocks(ctx, p.workspace, items, shown, covered, loc); err != nil {
		return nil, err
	}
	if !p.HideIncidents {
		if view.Incidents, err = s.incidents(ctx, q, p.workspace, shown); err != nil {
			return nil, err
		}
	}
	view.State = overall(view.Blocks)
	body, err := json.Marshal(view)
	if err != nil {
		return nil, err
	}
	// The moment of the build alone is no change.
	view.BuiltMS = 0
	stable, err := json.Marshal(view)
	if err != nil {
		return nil, err
	}
	var packed bytes.Buffer
	zipper := gzip.NewWriter(&packed)
	if _, err := zipper.Write(body); err != nil {
		return nil, err
	}
	if err := zipper.Close(); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(stable)
	return &Snapshot{Body: body, Gzip: packed.Bytes(), ETag: fmt.Sprintf("\"%x\"", digest[:12])}, nil
}

// shownItems names the page's objects as visitors see them.
type shownItems map[windows.Object]string

func (i shownItems) of(kind string) []string {
	var ids []string
	for o := range i {
		if o.Type == kind {
			ids = append(ids, o.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *Service) blocks(ctx context.Context, ws string, items []Item, shown shownItems, covered map[windows.Object]bool, loc *time.Location) ([]Block, error) {
	facts := make(map[string]map[string]Facts, len(s.sources))
	for kind, source := range s.sources {
		if ids := shown.of(kind); len(ids) > 0 {
			found, err := source.Facts(ctx, ws, ids, loc)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", kind, err)
			}
			facts[kind] = found
		}
	}
	blocks := make([]Block, 0, len(items))
	for _, item := range items {
		object := windows.Object{Type: item.Kind, ID: item.ID}
		block := Block{Kind: item.Kind, Name: shown[object], Maintenance: covered[object], Facts: facts[item.Kind][item.ID]}
		if item.Kind == Server {
			block.Load = chosenLoad(block.Load, item.Metrics)
		}
		blocks = append(blocks, block)
	}
	return blocks, nil
}

// chosenLoad keeps the values the team chose for a server (S21-BLK-4).
func chosenLoad(all map[string][]Point, chosen []string) map[string][]Point {
	out := make(map[string][]Point, len(chosen))
	for _, metric := range chosen {
		out[metric] = append([]Point{}, all[metric]...)
	}
	return out
}

// overall is the worst state of the page. Trouble under maintenance is planned, so it is no outage.
func overall(blocks []Block) string {
	order := []string{Unknown, Up, inMaintenance, Degraded, Down}
	worst := 0
	for _, b := range blocks {
		state := b.State
		if b.Maintenance && (state == Down || state == Degraded) {
			state = inMaintenance
		}
		worst = max(worst, slices.Index(order, state))
	}
	return order[worst]
}

func (s *Service) maintenance(ctx context.Context, q db.Querier, ws string, shown shownItems) ([]Maintenance, map[windows.Object]bool, error) {
	ahead, err := s.windows.Ahead(ctx, q, ws, s.clock.Now().Add(windowsAhead))
	if err != nil {
		return nil, nil, err
	}
	out, covered := []Maintenance{}, make(map[windows.Object]bool)
	for _, o := range ahead {
		m := Maintenance{StartMS: o.StartMS, EndMS: o.EndMS, Text: o.Text}
		for object, name := range shown {
			if !o.Covers(object) {
				continue
			}
			m.Objects = append(m.Objects, name)
			covered[object] = covered[object] || o.StartMS <= s.clock.Now().UnixMilli()
		}
		if len(m.Objects) > 0 {
			slices.Sort(m.Objects)
			out = append(out, m)
		}
	}
	return out, covered, nil
}

func (s *Service) incidents(ctx context.Context, q db.Querier, ws string, shown shownItems) ([]Incident, error) {
	now := s.clock.Now()
	since := now.Add(-incidentWindow).UnixMilli()
	covers := make(map[string]windows.Cover, 3)
	objects := make([]windows.Object, 0, len(shown))
	for _, kind := range []string{Site, Heartbeat, Server} {
		ids := shown.of(kind)
		if len(ids) == 0 {
			continue
		}
		for _, id := range ids {
			objects = append(objects, windows.Object{Type: kind, ID: id})
		}
		// An incident of the last 30 days may have begun before them.
		cover, err := windows.CoverOf(ctx, q, ws, kind, since-incidentWindow.Milliseconds(), now.UnixMilli())
		if err != nil {
			return nil, err
		}
		covers[kind] = cover
	}
	found, err := alerting.Outages(ctx, q, ws, objects, since)
	if err != nil {
		return nil, err
	}
	// The open ones come first, so the cut leaves out only old ones that ended (S21-INC-1).
	kept := found[:0]
	for _, o := range found {
		end := now.UnixMilli()
		if o.EndMS != nil {
			end = *o.EndMS
		}
		inside := windows.Overlap(covers[o.Object.Type].For(o.Object.ID), o.StartMS, end)
		if inside > 0 && inside >= end-o.StartMS {
			continue
		}
		if kept = append(kept, o); len(kept) == maxIncidents {
			break
		}
	}
	slices.SortFunc(kept, func(a, b alerting.Outage) int {
		return cmp.Or(cmp.Compare(b.StartMS, a.StartMS), cmp.Compare(b.ID, a.ID))
	})
	out, ids := []Incident{}, []string{}
	for _, o := range kept {
		state := Down
		if o.Degraded {
			state = Degraded
		}
		out = append(out, Incident{Object: shown[o.Object], State: state, StartMS: o.StartMS, EndMS: o.EndMS, Messages: []PublicMessage{}})
		ids = append(ids, o.ID)
	}
	messages, err := messagesOf(ctx, q, ws, ids)
	for _, m := range messages {
		incident := &out[slices.Index(ids, m.incident)]
		incident.Messages = append(incident.Messages, PublicMessage{AtMS: m.Created, Text: m.Text})
	}
	return out, err
}
