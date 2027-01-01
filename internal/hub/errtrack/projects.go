package errtrack

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/settings/counters"
)

// ProjectChanges contains validated updates to a project's writable settings.
type ProjectChanges struct {
	Name, Platform, IPMode, MinAlertLevel                           *string
	AllowedOrigins, AlertEnvs                                       *[]string
	RateLimit, RetentionDays, BudgetMiB, MaxIssues                  *int
	Paused, ScrubEnabled, KeepEmail, KeepExtra, AlertIncludeMessage *bool
	SetMute                                                         bool
	MutedUntil                                                      *int64
}

// Project is the session representation of a live error project.
type Project struct {
	ID                  string   `json:"id"`
	IntID               int64    `json:"int_id"`
	Name                string   `json:"name"`
	Platform            string   `json:"platform"`
	DSN                 *string  `json:"dsn"`
	PublicKey           string   `json:"public_key"`
	AllowedOrigins      []string `json:"allowed_origins"`
	RateLimit           int      `json:"rate_limit_per_min"`
	RetentionDays       int      `json:"retention_d"`
	BudgetMiB           int      `json:"storage_budget_mb"`
	MaxIssues           int      `json:"max_issues"`
	Paused              bool     `json:"paused"`
	MutedUntil          *int64   `json:"muted_until_ms"`
	ScrubEnabled        bool     `json:"scrub_enabled"`
	IPMode              string   `json:"ip_mode"`
	KeepEmail           bool     `json:"keep_email"`
	KeepExtra           bool     `json:"keep_extra"`
	AlertIncludeMessage bool     `json:"alert_include_message"`
	MinAlertLevel       string   `json:"min_alert_level"`
	AlertEnvs           []string `json:"alert_envs"`
	StoredBytes         int64    `json:"stored_bytes"`
	Dropped             Drops    `json:"dropped"`
	LastEvent           *int64   `json:"last_event_ms"`
	Created             int64    `json:"created"`
	Updated             int64    `json:"updated"`
}

// Drops reports the persisted project counters.
type Drops struct {
	Rate    int64 `json:"rate"`
	Size    int64 `json:"size"`
	Invalid int64 `json:"invalid"`
	Flood   int64 `json:"flood"`
	Budget  int64 `json:"budget"`
}

// ProjectDetail includes the project's currently stored usage.
type ProjectDetail struct {
	Project
	Usage ProjectUsage `json:"usage"`
}

// ProjectUsage counts currently retained events and issues.
type ProjectUsage struct {
	Events     int64 `json:"events"`
	Issues     int64 `json:"issues"`
	Unresolved int64 `json:"unresolved"`
	// HubFull says that the events of all projects together reached the hub's budget (S4-STO-2).
	HubFull bool `json:"hub_full"`
}

func (p projectRow) view() Project {
	return Project{
		ID: p.id, IntID: p.intID, Name: p.name, Platform: p.platform, PublicKey: p.publicKey,
		AllowedOrigins: p.allowedOrigins, RateLimit: p.rateLimit, RetentionDays: p.retentionDays,
		BudgetMiB: p.budgetMiB, MaxIssues: p.maxIssues, Paused: p.paused, MutedUntil: p.mutedUntil,
		ScrubEnabled: p.scrubEnabled, IPMode: p.ipMode, KeepEmail: p.keepEmail, KeepExtra: p.keepExtra,
		AlertIncludeMessage: p.alertIncludeMessage, MinAlertLevel: p.minAlertLevel, AlertEnvs: p.alertEnvs,
		StoredBytes: p.storedBytes, Dropped: Drops{p.droppedRate, p.droppedSize, p.droppedInvalid, p.droppedFlood, p.droppedBudget},
		LastEvent: p.lastEvent, Created: p.created, Updated: p.updated,
	}
}

// ListProjects returns one page of live workspace projects with their usage, in name and ID order (S4-API-14).
func (s *Service) ListProjects(ctx context.Context, workspace, afterName, afterID string, limit int) ([]ProjectDetail, error) {
	return listProjects(ctx, s.db.Reader(), workspace, afterName, afterID, limit)
}

// ProjectDetail returns the scoped project and its usage.
func (s *Service) ProjectDetail(ctx context.Context, q db.Querier, workspace, id string) (ProjectDetail, error) {
	if q == nil {
		q = s.db.Reader()
	}
	p, err := readProject(ctx, q, projectScope{workspace, id})
	if err != nil {
		return ProjectDetail{}, err
	}
	usage, err := projectUsage(ctx, q, p.scope())
	return ProjectDetail{Project: p.view(), Usage: usage}, err
}

type projectAudit struct {
	Name  string `json:"name"`
	IntID int64  `json:"int_id"`
}

type valueChange[T any] struct {
	From T `json:"from"`
	To   T `json:"to"`
}

type projectChangesAudit struct {
	Fields              []string             `json:"fields"`
	ScrubEnabled        *valueChange[bool]   `json:"scrub_enabled,omitempty"`
	IPMode              *valueChange[string] `json:"ip_mode,omitempty"`
	KeepEmail           *valueChange[bool]   `json:"keep_email,omitempty"`
	KeepExtra           *valueChange[bool]   `json:"keep_extra,omitempty"`
	AlertIncludeMessage *valueChange[bool]   `json:"alert_include_message,omitempty"`
}

func applySetting[T comparable](current *T, input *T, field string, fields *[]string) *valueChange[T] {
	if input == nil || *current == *input {
		return nil
	}
	change := valueChange[T]{From: *current, To: *input}
	*current = *input
	*fields = append(*fields, field)
	return &change
}

func applyList(current *[]string, input *[]string, field string, fields *[]string) {
	if input != nil && !slices.Equal(*current, *input) {
		*current = *input
		*fields = append(*fields, field)
	}
}

func (x ProjectChanges) apply(p *projectRow) projectChangesAudit {
	a := projectChangesAudit{Fields: []string{}}
	applySetting(&p.name, x.Name, "name", &a.Fields)
	applySetting(&p.platform, x.Platform, "platform", &a.Fields)
	applyList(&p.allowedOrigins, x.AllowedOrigins, "allowed_origins", &a.Fields)
	applySetting(&p.rateLimit, x.RateLimit, "rate_limit_per_min", &a.Fields)
	applySetting(&p.retentionDays, x.RetentionDays, "retention_d", &a.Fields)
	applySetting(&p.budgetMiB, x.BudgetMiB, "storage_budget_mb", &a.Fields)
	applySetting(&p.maxIssues, x.MaxIssues, "max_issues", &a.Fields)
	applySetting(&p.paused, x.Paused, "paused", &a.Fields)
	if x.SetMute && !sameMute(p.mutedUntil, x.MutedUntil) {
		p.mutedUntil = x.MutedUntil
		a.Fields = append(a.Fields, "muted_until_ms")
	}
	a.ScrubEnabled = applySetting(&p.scrubEnabled, x.ScrubEnabled, "scrub_enabled", &a.Fields)
	a.IPMode = applySetting(&p.ipMode, x.IPMode, "ip_mode", &a.Fields)
	a.KeepEmail = applySetting(&p.keepEmail, x.KeepEmail, "keep_email", &a.Fields)
	a.KeepExtra = applySetting(&p.keepExtra, x.KeepExtra, "keep_extra", &a.Fields)
	a.AlertIncludeMessage = applySetting(&p.alertIncludeMessage, x.AlertIncludeMessage, "alert_include_message", &a.Fields)
	applySetting(&p.minAlertLevel, x.MinAlertLevel, "min_alert_level", &a.Fields)
	applyList(&p.alertEnvs, x.AlertEnvs, "alert_envs", &a.Fields)
	return a
}

func sameMute(before, after *int64) bool {
	if before == nil || after == nil {
		return before == after
	}
	return *before == *after
}

// CreateProject applies quota, allocates the immutable SDK ID and stores its keys. A repeated request returns the
// project it already made (S0-HTTP-20).
func (s *Service) CreateProject(ctx context.Context, tx *db.Tx, q *quota.Service, workspace string, x ProjectChanges, rid *string) (string, error) {
	if rid != nil {
		if id, err := projectByRID(ctx, tx, workspace, *rid); !errors.Is(err, db.ErrNotFound) {
			return id, err
		}
	}
	current, err := CountProjects(ctx, tx, workspace)
	if err != nil {
		return "", err
	}
	if err := q.Check(ctx, tx, workspace, QuotaColumn, current); err != nil {
		return "", err
	}
	n, err := counters.Next(ctx, tx, "error_project_int_id")
	if err != nil {
		return "", err
	}
	scope := projectScope{workspace, db.NewID(s.clock)}
	var hashKey [32]byte
	rand.Read(hashKey[:])
	defer clear(hashKey[:])
	sealed, err := s.keys.Seal(projectTable, hashKeyColumn, scope.project, hashKey[:])
	if err != nil {
		return "", err
	}
	if err := insertProject(ctx, tx, scope, n, *x.Name, "other", makePublicKey(), sealed, rid); err != nil {
		return "", err
	}
	p, err := readProject(ctx, tx, scope)
	if err != nil {
		return "", err
	}
	x.apply(&p)
	if err := saveProject(ctx, tx, p); err != nil {
		return "", err
	}
	return p.id, auditProject(ctx, tx, p, "error_project.create", projectAudit{p.name, p.intID})
}

// UpdateProject changes settings and audits changed fields in the same transaction.
func (s *Service) UpdateProject(ctx context.Context, tx *db.Tx, workspace, id string, x ProjectChanges) error {
	p, err := readProject(ctx, tx, projectScope{workspace, id})
	if err != nil {
		return err
	}
	stored := p
	meta := x.apply(&p)
	if p.retentionDays < stored.retentionDays || p.budgetMiB < stored.budgetMiB || p.maxIssues < stored.maxIssues {
		// The next cleanup deletes what no longer fits (S26-ACC-5).
		if err := access.MayDelete(ctx); err != nil {
			return err
		}
	}
	if err := saveProject(ctx, tx, p); err != nil {
		return err
	}
	if slices.Contains(meta.Fields, "rate_limit_per_min") {
		scope := p.scope()
		tx.AfterCommit(func() {
			s.mu.Lock()
			delete(s.buckets, scope)
			s.mu.Unlock()
		})
	}
	return auditProject(ctx, tx, p, "error_project.update", meta)
}

// RotateKey replaces a project's SDK key atomically.
func (s *Service) RotateKey(ctx context.Context, tx *db.Tx, workspace, id string) error {
	p, err := readProject(ctx, tx, projectScope{workspace, id})
	if err != nil {
		return err
	}
	p.publicKey = makePublicKey()
	if err := saveProject(ctx, tx, p); err != nil {
		return err
	}
	return auditProject(ctx, tx, p, "error_project.rotate_key", projectAudit{p.name, p.intID})
}

// RemoveProject soft-deletes the project and writes its audit row.
func (s *Service) RemoveProject(ctx context.Context, tx *db.Tx, workspace, id string) error {
	p, err := readProject(ctx, tx, projectScope{workspace, id})
	if err != nil {
		return err
	}
	if err := s.DeleteProject(ctx, tx, workspace, id); err != nil {
		return err
	}
	return auditProject(ctx, tx, p, "error_project.delete", projectAudit{p.name, p.intID})
}

func makePublicKey() string {
	var key [16]byte
	rand.Read(key[:])
	return hex.EncodeToString(key[:])
}

func auditProject(ctx context.Context, tx *db.Tx, p projectRow, action string, meta any) error {
	return access.Audit(ctx, tx, access.Entry{
		Action: action, WorkspaceID: &p.workspace,
		TargetType: "error_project", TargetID: p.id, Meta: meta,
	})
}
