package api

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// Rule is the API view of an alert rule.
type Rule struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	TargetType string   `json:"target_type"`
	TargetID   string   `json:"target_id"`
	Threshold  float64  `json:"threshold"`
	DurationS  int      `json:"duration_s"`
	RepeatS    int      `json:"repeat_s"`
	Enabled    bool     `json:"enabled"`
	Global     bool     `json:"global"`
	Mandatory  bool     `json:"mandatory"`
	ChannelIDs []string `json:"channel_ids"`
	Created    int64    `json:"created"`
	Updated    int64    `json:"updated"`
}

const ruleColumns = `id, name, kind, target_type, target_id, threshold, duration_s, repeat_s, enabled, created, updated`

func (a *Routes) scanRule(row interface{ Scan(...any) error }) (Rule, error) {
	var r Rule
	if err := row.Scan(&r.ID, &r.Name, &r.Kind, &r.TargetType, &r.TargetID, &r.Threshold, &r.DurationS, &r.RepeatS,
		&r.Enabled, &r.Created, &r.Updated); err != nil {
		return r, err
	}
	r.Global = r.TargetID == ""
	if k, ok := a.Engine.Kind(r.Kind); ok {
		r.Mandatory = k.Mandatory
	}
	return r, nil
}

func (a *Routes) listRules(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	before, id := int64(math.MaxInt64), ""
	if page.HasCursor() {
		if err := page.DecodeCursor(&before, &id); err != nil {
			return err
		}
	}
	ctx := r.Context()
	s := scopeOf(ctx)
	q := a.DB.Reader()
	items, err := a.queryRules(ctx, q, `WHERE workspace_id IS ? AND (created < ? OR created = ? AND id < ?)
		ORDER BY created DESC, id DESC LIMIT ?`, s.id, before, before, id, page.Limit+1)
	if err != nil {
		return err
	}
	for i := range items {
		if err := a.withChannels(ctx, q, &items[i]); err != nil {
			return err
		}
	}
	return httpx.WritePage(w, page, items, func(r Rule) []any { return []any{r.Created, r.ID} })
}

func (a *Routes) getRule(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	rule, err := a.readRule(ctx, a.DB.Reader(), scopeOf(ctx), r.PathValue("id"))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, rule)
}

// ruleFields are the writable fields shared by create and PATCH.
type ruleFields struct {
	Name       *string   `json:"name"`
	Threshold  *float64  `json:"threshold"`
	DurationS  *int      `json:"duration_s"`
	RepeatS    *int      `json:"repeat_s"`
	Enabled    *bool     `json:"enabled"`
	ChannelIDs *[]string `json:"channel_ids"`
}

func (b ruleFields) validate(f httpx.FieldErrors) {
	if b.Name != nil {
		f.Add("name", httpx.NameError(*b.Name))
	}
	if b.Threshold != nil && (math.IsNaN(*b.Threshold) || math.IsInf(*b.Threshold, 0)) {
		f.Add("threshold", &httpx.FieldError{Code: "invalid", Message: "expected a finite number"})
	}
	if b.DurationS != nil && (*b.DurationS < 0 || *b.DurationS > 86400) {
		f.Add("duration_s", &httpx.FieldError{Code: "out_of_range", Message: "value must be between 0 and 86400"})
	}
	if b.RepeatS != nil && *b.RepeatS != 0 && (*b.RepeatS < 300 || *b.RepeatS > 604800) {
		f.Add("repeat_s", &httpx.FieldError{Code: "out_of_range", Message: "value must be 0 or between 300 and 604800"})
	}
	if b.ChannelIDs != nil && len(*b.ChannelIDs) > 50 {
		f.Add("channel_ids", &httpx.FieldError{Code: "too_long", Message: "at most 50 channels"})
	}
}

type createBody struct {
	ruleFields
	Kind       string `json:"kind"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
}

func (b createBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	if b.Name == nil {
		f.Add("name", &httpx.FieldError{Code: "required", Message: "name is required"})
	}
	b.validate(f)
	if b.Kind == "" {
		f.Add("kind", &httpx.FieldError{Code: "required", Message: "kind is required"})
	}
	if b.TargetType == "" {
		f.Add("target_type", &httpx.FieldError{Code: "required", Message: "target_type is required"})
	}
	if b.TargetID == "" || len(b.TargetID) > 64 {
		f.Add("target_id", &httpx.FieldError{Code: "required", Message: "target_id is required, at most 64 bytes"})
	}
	return f
}

type ruleMeta struct {
	Kind       string `json:"kind"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
}

func (a *Routes) createRule(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[createBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	s := scopeOf(ctx)
	k, ok := a.Engine.Kind(b.Kind)
	if !ok || k.SourceType != b.TargetType || k.HubLevel != s.hub() {
		return invalid("kind", "invalid", "kind is not registered for this target type and scope")
	}
	if k.Mandatory && b.Enabled != nil && !*b.Enabled {
		return fault(http.StatusConflict, "rule_mandatory", "this alert kind cannot be disabled")
	}
	id := db.NewID(a.Clock)
	var rule Rule
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, s.manage, s.target); err != nil {
			return err
		}
		if err := a.targetExists(ctx, tx, s, b.TargetType, b.TargetID); err != nil {
			return err
		}
		var channels []string
		if b.ChannelIDs != nil {
			channels = *b.ChannelIDs
		}
		if err := checkChannels(ctx, tx, s, channels); err != nil {
			return err
		}
		duplicate, err := ruleExists(ctx, tx, s, b.Kind, b.TargetType, b.TargetID)
		if err != nil {
			return err
		}
		if duplicate {
			return fault(http.StatusConflict, "rule_exists", "a rule for this kind and target already exists")
		}
		threshold, duration, repeat, enabled := k.Threshold, k.DurationS, 0, true
		if b.Threshold != nil {
			threshold = *b.Threshold
		}
		if b.DurationS != nil {
			duration = *b.DurationS
		}
		if b.RepeatS != nil {
			repeat = *b.RepeatS
		}
		if b.Enabled != nil {
			enabled = *b.Enabled
		}
		if err := insertRule(ctx, tx, Rule{
			ID: id, Name: strings.TrimSpace(*b.Name), Kind: b.Kind, TargetType: b.TargetType, TargetID: b.TargetID,
			Threshold: threshold, DurationS: duration, RepeatS: repeat, Enabled: enabled,
		}, s.id); err != nil {
			return err
		}
		if err := setChannels(ctx, tx, id, channels); err != nil {
			return err
		}
		if rule, err = a.readRule(ctx, tx, s, id); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "rule.create", WorkspaceID: s.id, TargetType: "rule", TargetID: id,
			Meta: ruleMeta{b.Kind, b.TargetType, b.TargetID},
		})
	})
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusCreated, rule)
}

type patchBody struct{ ruleFields }

func (b patchBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	b.validate(f)
	return f
}

type boolChange struct {
	From bool `json:"from"`
	To   bool `json:"to"`
}

type ruleUpdateMeta struct {
	Fields  []string    `json:"fields"`
	Enabled *boolChange `json:"enabled,omitempty"`
}

func (a *Routes) patchRule(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[patchBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	s := scopeOf(ctx)
	id := r.PathValue("id")
	var rule Rule
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, s.manage, s.target); err != nil {
			return err
		}
		current, err := a.readRule(ctx, tx, s, id)
		if err != nil {
			return err
		}
		if current.Mandatory && b.Enabled != nil && !*b.Enabled {
			return fault(http.StatusConflict, "rule_mandatory", "this alert kind cannot be disabled")
		}
		meta := ruleUpdateMeta{}
		set := func(field string, value any) error {
			meta.Fields = append(meta.Fields, field)
			return updateRule(ctx, tx, id, field, value)
		}
		type change struct {
			field   string
			changed bool
			value   any
		}
		var changes []change
		if b.Name != nil {
			changes = append(changes, change{"name", strings.TrimSpace(*b.Name) != current.Name, strings.TrimSpace(*b.Name)})
		}
		if b.Threshold != nil {
			changes = append(changes, change{"threshold", *b.Threshold != current.Threshold, *b.Threshold})
		}
		if b.DurationS != nil {
			changes = append(changes, change{"duration_s", *b.DurationS != current.DurationS, *b.DurationS})
		}
		if b.RepeatS != nil {
			changes = append(changes, change{"repeat_s", *b.RepeatS != current.RepeatS, *b.RepeatS})
		}
		if b.Enabled != nil && *b.Enabled != current.Enabled {
			meta.Enabled = &boolChange{From: current.Enabled, To: *b.Enabled}
			changes = append(changes, change{"enabled", true, *b.Enabled})
		}
		for _, c := range changes {
			if c.changed {
				if err := set(c.field, c.value); err != nil {
					return err
				}
			}
		}
		if b.ChannelIDs != nil {
			next := slices.Clone(*b.ChannelIDs)
			slices.Sort(next)
			next = slices.Compact(next)
			if !slices.Equal(next, current.ChannelIDs) {
				if err := checkChannels(ctx, tx, s, next); err != nil {
					return err
				}
				if err := setChannels(ctx, tx, id, next); err != nil {
					return err
				}
				meta.Fields = append(meta.Fields, "channel_ids")
			}
		}
		if len(meta.Fields) > 0 {
			if err := updateRule(ctx, tx, id, "updated", tx.Now().UnixMilli()); err != nil {
				return err
			}
		}
		if rule, err = a.readRule(ctx, tx, s, id); err != nil {
			return err
		}
		if len(meta.Fields) == 0 {
			return nil
		}
		slices.Sort(meta.Fields)
		return access.Audit(ctx, tx, access.Entry{Action: "rule.update", WorkspaceID: s.id, TargetType: "rule", TargetID: id, Meta: meta})
	})
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, rule)
}

func (a *Routes) deleteRule(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	s := scopeOf(ctx)
	id := r.PathValue("id")
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, s.manage, s.target); err != nil {
			return err
		}
		current, err := a.readRule(ctx, tx, s, id)
		if err != nil {
			return err
		}
		if current.Global {
			return fault(http.StatusConflict, "rule_global", "a global rule cannot be deleted; disable it instead")
		}
		if err := deleteRule(ctx, tx, id); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "rule.delete", WorkspaceID: s.id, TargetType: "rule", TargetID: id,
			Meta: ruleMeta{current.Kind, current.TargetType, current.TargetID},
		})
	})
	if err != nil {
		return found(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// targetExists checks a rule target inside the transaction. The hub source has one target, "hub"; any other
// source asks its resolver, and a source without one accepts no target.
func (a *Routes) targetExists(ctx context.Context, q db.Querier, s scope, targetType, targetID string) error {
	if s.hub() && targetType == "hub" {
		if targetID != "hub" {
			return db.ErrNotFound
		}
		return nil
	}
	resolver, _ := a.Engine.Source(targetType)
	if resolver == nil {
		return db.ErrNotFound
	}
	exists, err := resolver.Exists(ctx, q, s.workspaceID(), targetID)
	if err != nil {
		return err
	}
	if !exists {
		return db.ErrNotFound
	}
	return nil
}
