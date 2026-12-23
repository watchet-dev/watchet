package status

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/windows"
)

// QuotaColumn is the limit of a workspace's pages (S21-PG-2).
const QuotaColumn = "status_pages"

// Service keeps the pages and serves their snapshots.
type Service struct {
	db      *db.DB
	clock   clock.Clock
	quota   *quota.Service
	windows *windows.Service
	sources map[string]Source

	building chan struct{} // at most two snapshots are built at once in the hub

	mu      sync.RWMutex
	public  map[string]*entry // the pages visitors may open, by slug
	changes int64
	applied map[string]int64 // the last change of a workspace's pages that took effect
}

// New constructs the service of status pages.
func New(d *db.DB, c clock.Clock, q *quota.Service, w *windows.Service) *Service {
	return &Service{
		db: d, clock: c, quota: q, windows: w, sources: make(map[string]Source, len(kinds)), building: make(chan struct{}, 2),
		public: make(map[string]*entry), applied: make(map[string]int64),
	}
}

// RegisterSource adds the objects of one kind.
func (s *Service) RegisterSource(kind string, source Source) { s.sources[kind] = source }

// RegisterQuota adds the limit of pages: one by default, at most ten (S21-PG-2).
func (s *Service) RegisterQuota() error {
	if err := s.quota.RegisterUpTo(QuotaColumn, 1, 10); err != nil {
		return err
	}
	return s.quota.Count(QuotaColumn, countPages)
}

// names returns the names of a workspace's objects by kind and id.
func (s *Service) names(ctx context.Context, q db.Querier, ws string) (map[string]map[string]string, error) {
	out := make(map[string]map[string]string, len(s.sources))
	for kind, source := range s.sources {
		items, err := source.List(ctx, q, ws)
		if err != nil {
			return nil, err
		}
		out[kind] = make(map[string]string, len(items))
		for _, item := range items {
			out[kind][item.ID] = item.Name
		}
	}
	return out, nil
}

// known keeps the blocks whose objects still exist, with their names (S21-BLK-1).
func known(names map[string]map[string]string, items []Item) []Item {
	out := make([]Item, 0, len(items))
	for _, item := range items {
		if name, ok := names[item.Kind][item.ID]; ok {
			item.Name = name
			out = append(out, item)
		}
	}
	return out
}

// Object is something a block can show.
type Object struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Overview is what the section of status pages shows: the pages, and what a page can hold.
type Overview struct {
	Items   []Page   `json:"items"`
	Objects []Object `json:"objects"`
	Limit   int      `json:"limit"` // how many pages the workspace may have
}

func objects(names map[string]map[string]string) []Object {
	out := []Object{}
	for kind, items := range names {
		for id, name := range items {
			out = append(out, Object{Kind: kind, ID: id, Name: name})
		}
	}
	slices.SortFunc(out, func(a, b Object) int {
		return cmp.Or(cmp.Compare(slices.Index(kinds, a.Kind), slices.Index(kinds, b.Kind)),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// List returns the workspace's pages with their blocks.
func (s *Service) List(ctx context.Context, q db.Querier, ws string) (Overview, error) {
	pages, err := listPages(ctx, q, ws)
	if err != nil {
		return Overview{}, err
	}
	names, err := s.names(ctx, q, ws)
	if err != nil {
		return Overview{}, err
	}
	for n := range pages {
		items, err := pageItems(ctx, q, pages[n].ID)
		if err != nil {
			return Overview{}, err
		}
		pages[n].Items = known(names, items)
	}
	limit, err := s.quota.Limit(ctx, q, ws, QuotaColumn)
	return Overview{Items: append([]Page{}, pages...), Objects: objects(names), Limit: limit}, err
}

// Get returns one page with its blocks.
func (s *Service) Get(ctx context.Context, q db.Querier, ws, id string) (Page, error) {
	p, err := readPage(ctx, q, ws, id)
	if err != nil {
		return Page{}, err
	}
	names, err := s.names(ctx, q, ws)
	if err != nil {
		return Page{}, err
	}
	items, err := pageItems(ctx, q, id)
	p.Items = known(names, items)
	return p, err
}

// Create adds a page and returns its id.
func (s *Service) Create(ctx context.Context, tx *db.Tx, ws, actor string, in Input) (string, error) {
	if in.RID != nil {
		if id, err := pageByRID(ctx, tx, ws, in.RID); !errors.Is(err, db.ErrNotFound) {
			return id, err
		}
	}
	n, err := countPages(ctx, tx, ws)
	if err != nil {
		return "", err
	}
	if err := s.quota.Check(ctx, tx, ws, QuotaColumn, n); err != nil {
		return "", err
	}
	p := Page{ID: db.NewID(s.clock), workspace: ws, rid: in.RID, Created: tx.Now().UnixMilli()}
	return p.ID, s.save(ctx, tx, p, actor, "create", in)
}

// Update replaces a page's settings and blocks; without a slug it keeps the one it has.
func (s *Service) Update(ctx context.Context, tx *db.Tx, ws, actor, id string, in Input) error {
	p, err := readPage(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	return s.save(ctx, tx, p, actor, "update", in)
}

func (s *Service) save(ctx context.Context, tx *db.Tx, p Page, actor, action string, in Input) error {
	if in.Slug != "" {
		p.Slug = in.Slug
	} else if p.Slug == "" {
		p.Slug = randomSlug()
	}
	if taken, err := slugTaken(ctx, tx, p.Slug, p.ID); err != nil {
		return err
	} else if taken {
		return &httpx.Error{Status: http.StatusConflict, Code: "slug_taken", Message: "another page has this address"}
	}
	names, err := s.names(ctx, tx, p.workspace)
	if err != nil {
		return err
	}
	if len(known(names, in.Items)) != len(in.Items) {
		return &httpx.Error{
			Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
			Fields: httpx.FieldErrors{"items": {Code: "not_found", Message: "an object is not in this workspace"}},
		}
	}
	items := make([]Item, len(in.Items))
	for n, item := range in.Items {
		item.PublicName = strings.TrimSpace(item.PublicName)
		items[n] = item
	}
	p.Title, p.Intro, p.Lang, p.TimeZone = strings.TrimSpace(in.Title), strings.TrimSpace(in.Intro), in.Lang, in.TimeZone
	p.Enabled, p.Indexed, p.HideIncidents, p.Updated = in.Enabled, in.Indexed, in.HideIncidents, tx.Now().UnixMilli()
	if err := putPage(ctx, tx, p); err != nil {
		return err
	}
	if err := setItems(ctx, tx, p.ID, items); err != nil {
		return err
	}
	if err := s.changed(ctx, tx, p.workspace); err != nil {
		return err
	}
	return audit(ctx, tx, p, actor, action)
}

// Delete removes a page; its address is free again.
func (s *Service) Delete(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	p, err := readPage(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if err := deletePage(ctx, tx, ws, id); err != nil {
		return err
	}
	if err := s.changed(ctx, tx, ws); err != nil {
		return err
	}
	return audit(ctx, tx, p, actor, "delete")
}

type auditMeta struct {
	Title string `json:"title"`
	Slug  string `json:"slug"`
}

func audit(ctx context.Context, tx *db.Tx, p Page, actor, action string) error {
	return access.Audit(ctx, tx, access.Entry{
		Actor: actor, Action: "status." + action, WorkspaceID: &p.workspace, TargetType: "status_page", TargetID: p.ID,
		Meta: auditMeta{Title: p.Title, Slug: p.Slug},
	})
}
