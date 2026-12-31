package windows

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

const (
	// MaxWindows is the number of unfinished windows a workspace may hold (S20-WIN-4).
	MaxWindows = 100
	maxObjects = 200
	maxText    = 500

	// Lead is how long before its start a run is created (S20-RUN-1).
	Lead = 2 * time.Minute

	pruneChunk = 5000
	// keepFinished keeps a finished window for a day, so a repeated request still finds its rid (S20-API-3).
	keepFinished = 24 * time.Hour
)

// Window is a planned maintenance as the API returns it.
type Window struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Schedule
	All         bool     `json:"all"`
	Objects     []Object `json:"items"`
	NextStartMS *int64   `json:"next_start_ms"`
	PublicText  string   `json:"public_text"` // for the visitors of status pages (S21-WIN-1)
	Created     int64    `json:"created"`
	Updated     int64    `json:"updated"`
	workspace   string
}

// Run is one occurrence of a window.
type Run struct {
	ID       string   `json:"id"`
	WindowID string   `json:"window_id"`
	Name     string   `json:"name"`
	All      bool     `json:"all"`
	StartMS  int64    `json:"start_ms"`
	EndMS    int64    `json:"end_ms"`
	Objects  []Object `json:"items,omitempty"`

	PublicText string `json:"public_text"`
}

// Item is an object a window may cover, with the group it is in.
type Item struct {
	ID, Name string
	GroupID  *string
}

// Lister returns a workspace's objects of one type; the package that owns their table provides it.
type Lister func(ctx context.Context, q db.Querier, ws string) ([]Item, error)

// Service validates, plans and audits windows.
type Service struct {
	db      *db.DB
	clock   clock.Clock
	listers map[string]Lister
}

// New constructs the window service.
func New(d *db.DB, c clock.Clock) *Service {
	return &Service{db: d, clock: c, listers: make(map[string]Lister, 5)}
}

// RegisterObjects adds the objects of one type.
func (s *Service) RegisterObjects(typ string, list Lister) { s.listers[typ] = list }

// Scope is what a window covers.
type Scope struct {
	All     bool     `json:"all"`
	Objects []Object `json:"items"`
}

func (s Scope) check(errs httpx.FieldErrors) {
	switch {
	case s.All && len(s.Objects) > 0:
		errs.Add("items", invalid("a window of the whole workspace names no objects"))
	case !s.All && len(s.Objects) == 0:
		errs.Add("items", &httpx.FieldError{Code: "required", Message: "choose at least one object"})
	case len(s.Objects) > maxObjects:
		errs.Add("items", &httpx.FieldError{Code: "too_long", Message: "a window covers at most 200 chosen objects"})
	case slices.ContainsFunc(s.Objects, func(o Object) bool {
		return !slices.Contains([]string{Site, Server, Heartbeat, Group}, o.Type)
	}):
		errs.Add("items", invalid("expected sites, servers, heartbeats or groups"))
	}
}

// Input is the body of a create or an edit.
type Input struct {
	Name string `json:"name"`
	Schedule
	Scope
	PublicText string  `json:"public_text"`
	RID        *string `json:"rid"`
}

// Validate checks everything that needs neither the clock nor the database.
func (i Input) Validate() httpx.FieldErrors {
	errs := httpx.FieldErrors{}
	errs.Add("name", httpx.NameError(i.Name))
	i.Schedule.check(errs)
	i.Scope.check(errs)
	errs.Add("public_text", textError(i.PublicText))
	errs.Add("rid", httpx.RIDError(i.RID))
	return errs
}

// StartInput is the body of "Start now".
type StartInput struct {
	Name        string `json:"name"`
	DurationMin int    `json:"duration_min"`
	Scope
	PublicText string  `json:"public_text"`
	RID        *string `json:"rid"`
}

// Validate checks everything that needs neither the clock nor the database.
func (i StartInput) Validate() httpx.FieldErrors {
	errs := httpx.FieldErrors{}
	errs.Add("name", httpx.NameError(i.Name))
	errs.Add("duration_min", durationError(i.DurationMin, Once))
	i.check(errs)
	errs.Add("public_text", textError(i.PublicText))
	errs.Add("rid", httpx.RIDError(i.RID))
	return errs
}

func textError(text string) *httpx.FieldError {
	if len([]rune(text)) > maxText {
		return &httpx.FieldError{Code: "too_long", Message: "expected at most 500 characters"}
	}
	return nil
}

func fieldError(field string, problem *httpx.FieldError) error {
	return &httpx.Error{
		Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
		Fields: httpx.FieldErrors{field: *problem},
	}
}

// catalog holds the workspace's objects a window can name, by type and id.
type catalog map[string]map[string]Item

func (s *Service) catalog(ctx context.Context, q db.Querier, ws string) (catalog, error) {
	out := make(catalog, len(s.listers))
	for typ, list := range s.listers {
		items, err := list(ctx, q, ws)
		if err != nil {
			return nil, err
		}
		out[typ] = make(map[string]Item, len(items))
		for _, item := range items {
			out[typ][item.ID] = item
		}
	}
	return out, nil
}

// known returns the objects that still exist, with their names (S20-WIN-3).
func (c catalog) known(objects []Object) []Object {
	out := make([]Object, 0, len(objects))
	for _, o := range objects {
		if item, ok := c[o.Type][o.ID]; ok {
			out = append(out, Object{Type: o.Type, ID: o.ID, Name: item.Name})
		}
	}
	return out
}

// resolve expands chosen objects into the ones a run covers, a group into its items (S20-RUN-2).
func (c catalog) resolve(objects []Object) []Object {
	seen := make(map[Object]bool)
	add := func(typ, id string) { seen[Object{Type: typ, ID: id}] = true }
	for _, o := range c.known(objects) {
		if o.Type != Group {
			add(o.Type, o.ID)
			continue
		}
		for typ, items := range c {
			for id, item := range items {
				if item.GroupID != nil && *item.GroupID == o.ID {
					add(typ, id)
				}
			}
		}
	}
	out := make([]Object, 0, len(seen))
	for o := range seen {
		out = append(out, o)
	}
	return out
}

func (s *Service) checkObjects(ctx context.Context, q db.Querier, ws string, scope Scope) ([]Object, error) {
	if scope.All {
		return nil, nil
	}
	objects, err := s.catalog(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	chosen := make([]Object, 0, len(scope.Objects))
	for _, o := range scope.Objects {
		if _, ok := objects[o.Type][o.ID]; !ok {
			return nil, fieldError("items", &httpx.FieldError{Code: "not_found", Message: "an object is not in this workspace"})
		}
		if key := (Object{Type: o.Type, ID: o.ID}); !slices.Contains(chosen, key) {
			chosen = append(chosen, key)
		}
	}
	return chosen, nil
}

// firstStart finds the next start of a schedule or names the field that leaves none (S20-WIN-1).
func firstStart(s Schedule, now time.Time) (*int64, error) {
	start, ok := s.Next(now)
	if !ok {
		field := "until"
		if s.Repeat == Once {
			field = "start"
		}
		return nil, fieldError(field, &httpx.FieldError{Code: "past", Message: "the window has no start in the future"})
	}
	ms := start.UnixMilli()
	return &ms, nil
}

type auditMeta struct {
	Name string `json:"name"`
}

func audit(ctx context.Context, tx *db.Tx, ws, actor, action, id, name string) error {
	return access.Audit(ctx, tx, access.Entry{
		Actor: actor, Action: "maintenance." + action, WorkspaceID: &ws, TargetType: "maintenance", TargetID: id,
		Meta: auditMeta{Name: name},
	})
}

// checkLimit refuses a window the workspace has no room for next to its other unfinished ones (S20-WIN-4).
func checkLimit(ctx context.Context, q db.Querier, ws, id string, now int64) error {
	n, err := countWindows(ctx, q, ws, id, now)
	if err == nil && n >= MaxWindows {
		return &httpx.Error{Status: http.StatusConflict, Code: "window_limit", Message: "the workspace has the most maintenance windows it may hold"}
	}
	return err
}

// add stores a new window; repeated reports that its rid already made one (S20-API-3).
func (s *Service) add(ctx context.Context, tx *db.Tx, w *Window, scope Scope, rid *string) (repeated bool, err error) {
	if rid != nil {
		first, err := windowByRID(ctx, tx, w.workspace, *rid)
		if err == nil {
			*w = first
			return true, nil
		}
		if !errors.Is(err, db.ErrNotFound) {
			return false, err
		}
	}
	now := tx.Now().UnixMilli()
	if err := checkLimit(ctx, tx, w.workspace, "", now); err != nil {
		return false, err
	}
	objects, err := s.checkObjects(ctx, tx, w.workspace, scope)
	if err != nil {
		return false, err
	}
	w.ID, w.All, w.Created, w.Updated = db.NewID(s.clock), scope.All, now, now
	if err := insertWindow(ctx, tx, *w, rid); err != nil {
		return false, err
	}
	return false, setObjects(ctx, tx, w.ID, objects)
}

// Create plans a new window and returns its id.
func (s *Service) Create(ctx context.Context, tx *db.Tx, ws, actor string, in Input) (string, error) {
	w := Window{workspace: ws, Name: strings.TrimSpace(in.Name), Schedule: in.Schedule, PublicText: strings.TrimSpace(in.PublicText)}
	repeated, err := s.add(ctx, tx, &w, in.Scope, in.RID)
	if err != nil || repeated {
		return w.ID, err
	}
	// The start is checked after the rid: a late repeat of a create must not fail because its start has passed.
	if w.NextStartMS, err = firstStart(in.Schedule, tx.Now()); err != nil {
		return "", err
	}
	if err := setNext(ctx, tx, w.ID, w.NextStartMS); err != nil {
		return "", err
	}
	if err := s.plan(ctx, tx, w); err != nil {
		return "", err
	}
	return w.ID, audit(ctx, tx, ws, actor, "create", w.ID, w.Name)
}

// Start opens a window now for a number of minutes (S20-RUN-3).
func (s *Service) Start(ctx context.Context, tx *db.Tx, ws, actor string, in StartInput) (string, error) {
	now := tx.Now()
	w := Window{workspace: ws, Name: strings.TrimSpace(in.Name), PublicText: strings.TrimSpace(in.PublicText), Schedule: Schedule{
		Repeat: Once, Start: now.UTC().Format(localLayout), TimeZone: "UTC", DurationMin: in.DurationMin, Weekdays: []int{},
	}}
	repeated, err := s.add(ctx, tx, &w, in.Scope, in.RID)
	if err != nil || repeated {
		return w.ID, err
	}
	if err := s.insertRuns(ctx, tx, w, []time.Time{now}); err != nil {
		return "", err
	}
	return w.ID, audit(ctx, tx, ws, actor, "start", w.ID, w.Name)
}

// Update replaces a window's plan; runs that have started stay as they are (S20-RUN-4).
func (s *Service) Update(ctx context.Context, tx *db.Tx, ws, actor, id string, in Input) error {
	w, err := readWindow(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	now := tx.Now()
	if w.Repeat == Once {
		if begun, err := started(ctx, tx, id, now.UnixMilli()); err != nil {
			return err
		} else if begun {
			return &httpx.Error{Status: http.StatusConflict, Code: "window_started", Message: "the window has already started"}
		}
	}
	// An edit can give a finished window a new start.
	if err := checkLimit(ctx, tx, ws, id, now.UnixMilli()); err != nil {
		return err
	}
	objects, err := s.checkObjects(ctx, tx, ws, in.Scope)
	if err != nil {
		return err
	}
	w.PublicText = strings.TrimSpace(in.PublicText)
	w.Name, w.Schedule, w.All, w.Updated = strings.TrimSpace(in.Name), in.Schedule, in.All, now.UnixMilli()
	if w.NextStartMS, err = firstStart(in.Schedule, now); err != nil {
		return err
	}
	if err := errors.Join(dropUnstarted(ctx, tx, id, now.UnixMilli()), updateWindow(ctx, tx, w), setObjects(ctx, tx, id, objects)); err != nil {
		return err
	}
	if err := s.plan(ctx, tx, w); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, "update", id, w.Name)
}

// Delete removes a window and ends its running run now; past runs stay (S20-RUN-4).
func (s *Service) Delete(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	w, err := readWindow(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	if err := errors.Join(dropUnstarted(ctx, tx, id, now), endRuns(ctx, tx, id, now), deleteWindow(ctx, tx, ws, id)); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, "delete", id, w.Name)
}

// End finishes a running run now; one that is over stays as it is (S20-RUN-3).
func (s *Service) End(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	r, err := readRun(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	now := tx.Now().UnixMilli()
	if r.StartMS > now {
		return db.ErrNotFound
	}
	if r.EndMS <= now {
		return nil
	}
	if err := endRun(ctx, tx, ws, id, now); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, "end", r.WindowID, r.Name)
}

// Plan creates the runs that start within the lead time (S20-RUN-1).
func (s *Service) Plan(ctx context.Context) error {
	due, err := dueWindows(ctx, s.db.Reader(), s.clock.Now().Add(Lead).UnixMilli())
	if err != nil || len(due) == 0 {
		return err
	}
	return jobs.Each(ctx, due, func(w Window) string { return "maintenance window " + w.ID }, func(ctx context.Context, w Window) error {
		return s.db.Write(ctx, func(tx *db.Tx) error {
			// Read again: the window may have changed since.
			w, err := readWindow(ctx, tx, w.workspace, w.ID)
			if errors.Is(err, db.ErrNotFound) || err == nil && (w.NextStartMS == nil || *w.NextStartMS > tx.Now().Add(Lead).UnixMilli()) {
				return nil
			}
			if err != nil {
				return err
			}
			return s.plan(ctx, tx, w)
		})
	})
}

func (s *Service) plan(ctx context.Context, tx *db.Tx, w Window) error {
	limit := tx.Now().Add(Lead).UnixMilli()
	next := w.NextStartMS
	var starts []time.Time
	for next != nil && *next <= limit {
		start := time.UnixMilli(*next)
		starts = append(starts, start)
		next = nil
		if following, ok := w.Next(start); ok {
			ms := following.UnixMilli()
			next = &ms
		}
	}
	if len(starts) == 0 {
		return nil
	}
	if err := s.insertRuns(ctx, tx, w, starts); err != nil {
		return err
	}
	return setNext(ctx, tx, w.ID, next)
}

func (s *Service) insertRuns(ctx context.Context, tx *db.Tx, w Window, starts []time.Time) error {
	var objects []Object
	if !w.All {
		chosen, err := windowObjects(ctx, tx, w.ID)
		if err != nil {
			return err
		}
		all, err := s.catalog(ctx, tx, w.workspace)
		if err != nil {
			return err
		}
		objects = all.resolve(chosen)
	}
	for _, start := range starts {
		run := Run{
			ID: db.NewID(s.clock), WindowID: w.ID, Name: w.Name, All: w.All,
			StartMS: start.UnixMilli(), EndMS: start.Add(w.duration()).UnixMilli(), PublicText: w.PublicText,
		}
		if err := insertRun(ctx, tx, w.workspace, run, objects); err != nil {
			return err
		}
	}
	return nil
}

// Overview is a workspace's unfinished windows and running runs.
type Overview struct {
	Items   []Window `json:"items"`
	Running []Run    `json:"running"`
}

// List returns the workspace's overview (S20-API-1).
func (s *Service) List(ctx context.Context, q db.Querier, ws string) (Overview, error) {
	now := s.clock.Now().UnixMilli()
	items, err := listWindows(ctx, q, ws, now)
	if err != nil {
		return Overview{}, err
	}
	running, err := runningRuns(ctx, q, ws, now)
	if err != nil {
		return Overview{}, err
	}
	objects, err := s.catalog(ctx, q, ws)
	if err != nil {
		return Overview{}, err
	}
	for i := range items {
		if err := describe(ctx, q, objects, &items[i], now); err != nil {
			return Overview{}, err
		}
	}
	if err := describeRuns(ctx, q, objects, running); err != nil {
		return Overview{}, err
	}
	return Overview{Items: append([]Window{}, items...), Running: append([]Run{}, running...)}, nil
}

// describe fills what a window shows but does not store with it: its objects, and the start of a run that is already
// created for the coming minutes (S20-RUN-1).
func describe(ctx context.Context, q db.Querier, c catalog, w *Window, now int64) error {
	objects, err := namedObjects(ctx, q, c, w.ID, windowObjects)
	if err != nil {
		return err
	}
	w.Objects = objects
	next, err := nextRun(ctx, q, w.ID, now)
	if err == nil && next != nil {
		w.NextStartMS = next
	}
	return err
}

func describeRuns(ctx context.Context, q db.Querier, c catalog, runs []Run) error {
	for i := range runs {
		objects, err := namedObjects(ctx, q, c, runs[i].ID, runObjects)
		if err != nil {
			return err
		}
		runs[i].Objects = objects
	}
	return nil
}

func namedObjects(ctx context.Context, q db.Querier, c catalog, id string,
	read func(context.Context, db.Querier, string) ([]Object, error),
) ([]Object, error) {
	objects, err := read(ctx, q, id)
	return c.known(objects), err
}

// Get returns one window with its objects.
func (s *Service) Get(ctx context.Context, q db.Querier, ws, id string) (Window, error) {
	w, err := readWindow(ctx, q, ws, id)
	if err != nil {
		return Window{}, err
	}
	objects, err := s.catalog(ctx, q, ws)
	if err != nil {
		return Window{}, err
	}
	err = describe(ctx, q, objects, &w, s.clock.Now().UnixMilli())
	return w, err
}

// Run returns one run of the workspace.
func (*Service) Run(ctx context.Context, q db.Querier, ws, id string) (Run, error) {
	return readRun(ctx, q, ws, id)
}

// History returns past runs before a position, newest first, with the objects that still exist.
func (s *Service) History(ctx context.Context, q db.Querier, ws string, beforeMS int64, beforeID string, limit int) ([]Run, error) {
	runs, err := pastRuns(ctx, q, ws, s.clock.Now().UnixMilli(), beforeMS, beforeID, limit)
	if err != nil {
		return nil, err
	}
	objects, err := s.catalog(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	return runs, describeRuns(ctx, q, objects, runs)
}

func (s *Service) deleteChunks(ctx context.Context, query string, args ...any) error {
	for {
		var deleted int64
		err := s.db.WriteLow(ctx, func(tx *db.Tx) (err error) {
			deleted, err = deleteChunk(ctx, tx, query, append(args, pruneChunk)...)
			return err
		})
		if err != nil || deleted < pruneChunk {
			return err
		}
	}
}

// Prune deletes runs that ended before the cutoff and finished windows (S20-RET-1).
func (s *Service) Prune(ctx context.Context, now, cutoff time.Time) error {
	if err := s.deleteChunks(ctx, pruneRuns, cutoff.UnixMilli()); err != nil {
		return err
	}
	return s.deleteChunks(ctx, pruneWindows, now.Add(-keepFinished).UnixMilli(), now.UnixMilli())
}

// Purge deletes the windows and runs of a purged workspace.
func (s *Service) Purge(ctx context.Context, ws string) error {
	due, err := purgeDue(ctx, s.db.Reader(), ws, s.clock.Now().UnixMilli())
	if err != nil || !due {
		return err
	}
	return errors.Join(s.deleteChunks(ctx, purgeWindows, ws), s.deleteChunks(ctx, purgeRuns, ws))
}
