package quota

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

const (
	limitsAction = "workspace.limits"
	limitsPath   = "/api/watchet/workspaces/{id}/limits"
)

type routes struct {
	service *Service
	access  *access.Service
	db      *db.DB
}

// RegisterRoutes mounts the administrator workspace limits routes.
func (s *Service) RegisterRoutes(r *httpx.Router, authz *access.Service, d *db.DB) error {
	if err := authz.RegisterAction(access.Action{Name: "workspace.limits_read", Policy: access.Admin}); err != nil {
		return err
	}
	if err := authz.RegisterAction(access.Action{
		Name: limitsAction, Policy: access.Admin, Write: true, Confirm: true, Code: true,
	}); err != nil {
		return err
	}
	h := routes{service: s, access: authz, db: d}
	r.Handle("GET "+limitsPath, access.Admin, h.get)
	r.Handle("PATCH "+limitsPath, access.Admin, h.patch, httpx.Confirm(limitsAction))
	return nil
}

func (a routes) get(w http.ResponseWriter, r *http.Request) error {
	limits, err := a.service.Read(r.Context(), a.db.Reader(), r.PathValue("id"))
	if err != nil {
		return limitsError(err)
	}
	return httpx.JSON(w, http.StatusOK, limits)
}

type patchBody struct {
	AllowPrivateTargets *bool           `json:"allow_private_targets"`
	AllowHubStorage     *bool           `json:"allow_hub_storage"`
	Limits              map[string]*int `json:"limits"`
	service             *Service
}

func (b *patchBody) Validate() httpx.FieldErrors {
	fields := make(httpx.FieldErrors)
	for name, value := range b.Limits {
		switch _, registered := b.service.defaults[name]; {
		case !registered:
			fields["limits"] = httpx.FieldError{Code: "not_allowed", Message: "unregistered quota"}
		case value == nil:
			fields["limits."+name] = httpx.FieldError{Code: "invalid", Message: "expected an integer"}
		case *value < 0 || *value > b.service.highest(name):
			fields["limits."+name] = httpx.FieldError{
				Code: "out_of_range", Message: fmt.Sprintf("value must be between 0 and %d", b.service.highest(name)),
			}
		}
	}
	return fields
}

type change[T bool | int] struct {
	From T `json:"from"`
	To   T `json:"to"`
}

type limitsAudit struct {
	Fields              []string               `json:"fields"`
	AllowPrivateTargets *change[bool]          `json:"allow_private_targets,omitempty"`
	AllowHubStorage     *change[bool]          `json:"allow_hub_storage,omitempty"`
	Limits              map[string]change[int] `json:"limits,omitempty"`
}

func (b *patchBody) apply(limits *Limits) limitsAudit {
	meta := limitsAudit{Fields: []string{}}
	if next := b.AllowPrivateTargets; next != nil && *next != limits.AllowPrivateTargets {
		meta.AllowPrivateTargets = &change[bool]{From: limits.AllowPrivateTargets, To: *next}
		meta.Fields = append(meta.Fields, "allow_private_targets")
		limits.AllowPrivateTargets = *next
	}
	if next := b.AllowHubStorage; next != nil && *next != limits.AllowHubStorage {
		meta.AllowHubStorage = &change[bool]{From: limits.AllowHubStorage, To: *next}
		meta.Fields = append(meta.Fields, "allow_hub_storage")
		limits.AllowHubStorage = *next
	}
	for name, next := range b.Limits {
		if current := limits.Limits[name]; current != *next {
			if meta.Limits == nil {
				meta.Limits = make(map[string]change[int])
				meta.Fields = append(meta.Fields, "limits")
			}
			meta.Limits[name] = change[int]{From: current, To: *next}
			limits.Limits[name] = *next
		}
	}
	return meta
}

func (a routes) patch(w http.ResponseWriter, r *http.Request) error {
	body := patchBody{service: a.service}
	if err := httpx.DecodeInto(r, &body); err != nil {
		return err
	}
	ctx, id := r.Context(), r.PathValue("id")
	var limits Limits
	err := a.db.Write(ctx, func(tx *db.Tx) error {
		if err := a.access.Require(ctx, tx, limitsAction, ""); err != nil {
			return err
		}
		if err := a.access.RequireConfirm(ctx, tx, limitsAction, id); err != nil {
			return err
		}
		var err error
		limits, err = a.service.Read(ctx, tx, id)
		if err != nil {
			return err
		}
		meta := body.apply(&limits)
		if len(meta.Fields) != 0 {
			if err := a.service.update(ctx, tx, limits); err != nil {
				return err
			}
		}
		if meta.AllowPrivateTargets != nil && a.service.invalidate != nil {
			tx.AfterCommit(func() { a.service.invalidate(id) })
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: limitsAction, WorkspaceID: &id, TargetType: "workspace", TargetID: id, Meta: meta,
		})
	})
	if err != nil {
		return limitsError(err)
	}
	return httpx.JSON(w, http.StatusOK, limits)
}

func limitsError(err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	}
	return err
}
