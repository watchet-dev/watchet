// Package groups manages the workspace groups of sites, standalone SSL targets, servers and heartbeat monitors,
// and the shared part of their bulk actions (Stage 17).
package groups

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// MaxGroups is the number of groups a workspace may hold (S17-GRP-1).
const MaxGroups = 100

const maxName = 60

// Group is a workspace group with the number of items of each type in it.
type Group struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated"`
	Counts  Counts `json:"counts"`
}

// Counts holds the number of items of each type in a group; SSL counts standalone targets only.
type Counts struct {
	Sites      int `json:"sites"`
	SSL        int `json:"ssl"`
	Servers    int `json:"servers"`
	Heartbeats int `json:"heartbeats"`
}

// Counter returns the number of a type's items per group of a workspace; the package that owns the type's table
// provides it.
type Counter func(ctx context.Context, q db.Querier, ws string) (map[string]int, error)

// Service validates and audits group changes.
type Service struct {
	clock    clock.Clock
	counters map[string]Counter
}

// New constructs the group service.
func New(c clock.Clock) *Service { return &Service{clock: c, counters: make(map[string]Counter, 4)} }

// RegisterCount adds the counter of one type: "sites", "ssl", "servers" or "heartbeats".
func (s *Service) RegisterCount(kind string, count Counter) { s.counters[kind] = count }

// List returns every group of the workspace by name, ignoring case, with its item counts.
func (s *Service) List(ctx context.Context, q db.Querier, ws string) ([]Group, error) {
	items, err := listGroups(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(items, func(a, b Group) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return items, s.count(ctx, q, ws, items)
}

func (s *Service) count(ctx context.Context, q db.Querier, ws string, items []Group) error {
	for kind, counter := range s.counters {
		counts, err := counter(ctx, q, ws)
		if err != nil {
			return err
		}
		for i := range items {
			n := counts[items[i].ID]
			switch kind {
			case "sites":
				items[i].Counts.Sites = n
			case "ssl":
				items[i].Counts.SSL = n
			case "servers":
				items[i].Counts.Servers = n
			case "heartbeats":
				items[i].Counts.Heartbeats = n
			}
		}
	}
	return nil
}

// Create stores a new group (S17-GRP-1).
func (s *Service) Create(ctx context.Context, tx *db.Tx, ws, actor, name string) (Group, error) {
	name, existing, err := checkName(ctx, tx, ws, "", name)
	if err != nil {
		return Group{}, err
	}
	if len(existing) >= MaxGroups {
		return Group{}, &httpx.Error{Status: http.StatusConflict, Code: "group_limit", Message: "the workspace has the most groups it may hold"}
	}
	now := tx.Now().UnixMilli()
	g := Group{ID: db.NewID(s.clock), Name: name, Created: now, Updated: now}
	if err := insertGroup(ctx, tx, ws, g); err != nil {
		return Group{}, err
	}
	return g, audit(ctx, tx, ws, actor, "group.create", g.ID, meta{Name: name})
}

// Rename changes a group's name; the same name again changes nothing.
func (s *Service) Rename(ctx context.Context, tx *db.Tx, ws, actor, id, name string) (Group, error) {
	before, err := s.read(ctx, tx, ws, id)
	if err != nil {
		return Group{}, err
	}
	name, _, err = checkName(ctx, tx, ws, id, name)
	if err != nil || name == before.Name {
		return before, err
	}
	if err := renameGroup(ctx, tx, ws, id, name, tx.Now().UnixMilli()); err != nil {
		return Group{}, err
	}
	if err := audit(ctx, tx, ws, actor, "group.rename", id, meta{Name: name, From: before.Name}); err != nil {
		return Group{}, err
	}
	return s.read(ctx, tx, ws, id)
}

func (s *Service) read(ctx context.Context, q db.Querier, ws, id string) (Group, error) {
	g, err := readGroup(ctx, q, ws, id)
	if err != nil {
		return Group{}, err
	}
	items := []Group{g}
	return items[0], s.count(ctx, q, ws, items)
}

// Delete removes a group; its items stay, without a group (S17-GRP-3).
func (s *Service) Delete(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	g, err := readGroup(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if err := deleteGroup(ctx, tx, ws, id); err != nil {
		return err
	}
	return audit(ctx, tx, ws, actor, "group.delete", id, meta{Name: g.Name})
}

// Take resolves the group_id of a create or PATCH body (S17-ITM-1): null clears the group, an id must name a
// group of the workspace. present reports whether the body sets it.
func Take[M ~map[string]json.RawMessage](ctx context.Context, q db.Querier, ws string, input M) (group *string, present bool, err error) {
	raw, present := input["group_id"]
	if !present {
		return nil, false, nil
	}
	group, problem, err := field(ctx, q, ws, raw)
	if err == nil && problem != nil {
		err = validation("group_id", *problem)
	}
	return group, true, err
}

// Require checks that a group the item moves to is still in the workspace; nil is no group.
func Require(ctx context.Context, q db.Querier, ws string, group *string) error {
	if group == nil {
		return nil
	}
	found, err := Exists(ctx, q, ws, *group)
	if err == nil && !found {
		err = validation("group_id", *notFoundField())
	}
	return err
}

func field(ctx context.Context, q db.Querier, ws string, raw json.RawMessage) (*string, *httpx.FieldError, error) {
	id, ok := parseID(raw)
	if !ok {
		return nil, &httpx.FieldError{Code: "invalid", Message: "expected a group id or null"}, nil
	}
	if id == nil {
		return nil, nil, nil
	}
	found, err := Exists(ctx, q, ws, *id)
	if err != nil || !found {
		return nil, notFoundField(), err
	}
	return id, nil, nil
}

func parseID(raw json.RawMessage) (id *string, ok bool) {
	ok = json.Unmarshal(raw, &id) == nil
	return id, ok
}

func validation(name string, problem httpx.FieldError) error {
	return &httpx.Error{
		Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
		Fields: httpx.FieldErrors{name: problem},
	}
}

// Same reports whether two optional values are equal.
func Same[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func notFoundField() *httpx.FieldError {
	return &httpx.FieldError{Code: "not_found", Message: "group not found"}
}

func checkName(ctx context.Context, q db.Querier, ws, self, name string) (string, []Group, error) {
	name = strings.TrimSpace(name)
	var problem *httpx.FieldError
	switch {
	case name == "":
		problem = &httpx.FieldError{Code: "required", Message: "name is required"}
	case utf8.RuneCountInString(name) > maxName:
		problem = &httpx.FieldError{Code: "too_long", Message: "name exceeds 60 characters"}
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		problem = &httpx.FieldError{Code: "invalid", Message: "name contains a control character"}
	}
	if problem != nil {
		return "", nil, validation("name", *problem)
	}
	existing, err := listGroups(ctx, q, ws)
	if err != nil {
		return "", nil, err
	}
	if slices.ContainsFunc(existing, func(g Group) bool { return g.ID != self && strings.EqualFold(g.Name, name) }) {
		return "", nil, &httpx.Error{Status: http.StatusConflict, Code: "group_exists", Message: "a group with this name exists"}
	}
	return name, existing, nil
}

type meta struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
}

func audit(ctx context.Context, tx *db.Tx, ws, actor, action, id string, m meta) error {
	return access.Audit(ctx, tx, access.Entry{
		Actor: actor, Action: action, WorkspaceID: &ws, TargetType: "group", TargetID: id, Meta: m,
	})
}
