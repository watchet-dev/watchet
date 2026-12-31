package api

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/watchet-dev/watchet/internal/hub/errtrack"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type field[T any] struct {
	set     bool
	badType bool
	value   *T
}

func (f *field[T]) UnmarshalJSON(data []byte) error {
	f.set = true
	err := json.Unmarshal(data, &f.value)
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) {
		f.badType = true
		f.value = nil
		return nil
	}
	return err
}

type projectBody struct {
	Name                field[string]   `json:"name"`
	Platform            field[string]   `json:"platform"`
	AllowedOrigins      field[[]string] `json:"allowed_origins"`
	RateLimit           field[int]      `json:"rate_limit_per_min"`
	RetentionDays       field[int]      `json:"retention_d"`
	BudgetMiB           field[int]      `json:"storage_budget_mb"`
	MaxIssues           field[int]      `json:"max_issues"`
	Paused              field[bool]     `json:"paused"`
	MutedUntil          field[int64]    `json:"muted_until_ms"`
	ScrubEnabled        field[bool]     `json:"scrub_enabled"`
	IPMode              field[string]   `json:"ip_mode"`
	KeepEmail           field[bool]     `json:"keep_email"`
	KeepExtra           field[bool]     `json:"keep_extra"`
	AlertIncludeMessage field[bool]     `json:"alert_include_message"`
	MinAlertLevel       field[string]   `json:"min_alert_level"`
	AlertEnvs           field[[]string] `json:"alert_envs"`
}

type createBody struct {
	projectBody
	RID *string `json:"rid"` // a repeated request makes no second project (S0-HTTP-20)
}

func (b createBody) Validate() httpx.FieldErrors {
	f := b.projectBody.Validate()
	if !b.Name.set {
		f.Add("name", httpx.NameError(""))
	}
	f.Add("rid", httpx.RIDError(b.RID))
	return f
}

var levels = []string{"fatal", "error", "warning", "info", "debug"}

func (b projectBody) Validate() httpx.FieldErrors {
	f := httpx.FieldErrors{}
	if b.Name.badType {
		invalid(f, "name")
	} else if b.Name.set {
		f.Add("name", httpx.NameError(value(b.Name)))
	}
	check(f, "platform", b.Platform, oneOf("laravel", "php", "javascript", "node", "python", "go", "other"))
	check(f, "ip_mode", b.IPMode, oneOf("truncate", "full", "none"))
	check(f, "min_alert_level", b.MinAlertLevel, oneOf(levels...))
	check(f, "rate_limit_per_min", b.RateLimit, between(1, 600))
	check(f, "retention_d", b.RetentionDays, between(1, 90))
	check(f, "storage_budget_mb", b.BudgetMiB, between(10, 1024))
	check(f, "max_issues", b.MaxIssues, between(10, 10000))
	for k, v := range map[string]field[bool]{
		"paused": b.Paused, "scrub_enabled": b.ScrubEnabled, "keep_email": b.KeepEmail,
		"keep_extra": b.KeepExtra, "alert_include_message": b.AlertIncludeMessage,
	} {
		check(f, k, v, func(bool) bool { return true })
	}
	if b.MutedUntil.badType || b.MutedUntil.value != nil && *b.MutedUntil.value < 0 {
		invalid(f, "muted_until_ms")
	}
	check(f, "allowed_origins", b.AllowedOrigins, func(items []string) bool {
		return distinct(items, 0, 20, func(origin string) string {
			if len(origin) > 255 {
				return ""
			}
			return errtrack.CanonicalOrigin(origin)
		})
	})
	check(f, "alert_envs", b.AlertEnvs, func(items []string) bool {
		return distinct(items, 0, 10, func(item string) string {
			if len(item) > 64 || strings.IndexFunc(item, unicode.IsControl) >= 0 {
				return ""
			}
			return item
		})
	})
	return f
}

func (b projectBody) changes() errtrack.ProjectChanges {
	if b.Name.value != nil {
		*b.Name.value = strings.TrimSpace(*b.Name.value)
	}
	if b.AllowedOrigins.value != nil {
		for i, origin := range *b.AllowedOrigins.value {
			(*b.AllowedOrigins.value)[i] = errtrack.CanonicalOrigin(origin)
		}
	}
	return errtrack.ProjectChanges{
		Name: b.Name.value, Platform: b.Platform.value, AllowedOrigins: b.AllowedOrigins.value,
		RateLimit: b.RateLimit.value, RetentionDays: b.RetentionDays.value, BudgetMiB: b.BudgetMiB.value,
		MaxIssues: b.MaxIssues.value, Paused: b.Paused.value, SetMute: b.MutedUntil.set, MutedUntil: b.MutedUntil.value,
		ScrubEnabled: b.ScrubEnabled.value, IPMode: b.IPMode.value, KeepEmail: b.KeepEmail.value, KeepExtra: b.KeepExtra.value,
		AlertIncludeMessage: b.AlertIncludeMessage.value, MinAlertLevel: b.MinAlertLevel.value, AlertEnvs: b.AlertEnvs.value,
	}
}

type issueBody struct {
	Status        string       `json:"status"`
	InNextRelease field[bool]  `json:"in_next_release"`
	IgnoreFor     field[int64] `json:"ignore_for_s"`
	IgnoreCount   field[int64] `json:"ignore_count"`
}

func (b issueBody) Validate() httpx.FieldErrors {
	f := httpx.FieldErrors{}
	if !oneOf("unresolved", "resolved", "ignored")(b.Status) {
		invalid(f, "status")
	}
	check(f, "in_next_release", b.InNextRelease, func(bool) bool { return b.Status == "resolved" })
	check(f, "ignore_for_s", b.IgnoreFor, func(n int64) bool { return b.Status == "ignored" && n >= 60 && n <= 2592000 })
	check(f, "ignore_count", b.IgnoreCount, func(n int64) bool { return b.Status == "ignored" && n >= 1 && n <= 1000000 })
	return f
}

func (b issueBody) changes() errtrack.IssueChanges {
	return errtrack.IssueChanges{
		Status: b.Status, InNextRelease: value(b.InNextRelease),
		IgnoreFor: b.IgnoreFor.value, IgnoreCount: b.IgnoreCount.value,
	}
}

// bulkStatuses maps a bulk action to the status it sets; the one other action is bulkDelete.
var bulkStatuses = map[string]string{"resolve": "resolved", "ignore": "ignored", "unresolve": "unresolved"}

const bulkDelete = "delete"

type bulkBody struct {
	IDs    []string `json:"ids"`
	Action string   `json:"action"`
}

func (b bulkBody) Validate() httpx.FieldErrors {
	f := httpx.FieldErrors{}
	if !distinct(b.IDs, 1, 100, func(s string) string { return s }) {
		invalid(f, "ids")
	}
	if bulkStatuses[b.Action] == "" && b.Action != bulkDelete {
		invalid(f, "action")
	}
	return f
}

func value[T any](f field[T]) T {
	if f.value != nil {
		return *f.value
	}
	var zero T
	return zero
}

func check[T any](f httpx.FieldErrors, name string, v field[T], valid func(T) bool) {
	if v.set && (v.badType || v.value == nil || !valid(*v.value)) {
		invalid(f, name)
	}
}

func invalid(f httpx.FieldErrors, name string) {
	f[name] = httpx.FieldError{Code: "invalid", Message: "invalid " + name}
}

func between(low, high int) func(int) bool {
	return func(n int) bool { return n >= low && n <= high }
}

func oneOf(values ...string) func(string) bool {
	return func(s string) bool { return slices.Contains(values, s) }
}

func distinct(items []string, low, high int, canonical func(string) string) bool {
	if len(items) < low || len(items) > high {
		return false
	}
	seen := make(map[string]bool, len(items))
	for _, raw := range items {
		value := canonical(raw)
		if value == "" || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}
