package heartbeats

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
)

const (
	minSeconds    = 60
	maxSeconds    = 31 * 24 * 3600
	defaultPeriod = 24 * 3600
	defaultGrace  = 3600
	maxMute       = 365 * 24 * time.Hour
)

// Fields holds the supplied write fields; they are validated against the stored heartbeat in the transaction.
type Fields map[string]json.RawMessage

// Validate defers validation to the service.
func (Fields) Validate() httpx.FieldErrors { return nil }

// knownFields are the fields a body may set; group_id is resolved by the caller, which can read the groups.
var knownFields = []string{"name", "schedule_kind", "period_s", "cron", "time_zone", "grace_s", "muted_until_ms", "group_id"}

// BodyFields are the names a heartbeat's body may set (S26-DOC-1).
func BodyFields() []string { return slices.Clone(knownFields) }

func invalid(fields httpx.FieldErrors, name, code, message string) {
	if _, exists := fields[name]; !exists {
		fields[name] = httpx.FieldError{Code: code, Message: message}
	}
}

// validate merges the input into the stored heartbeat (a zero one on create), applies the defaults of a new
// heartbeat and returns the names of the supplied fields (S10-HB-1, S10-AL-2).
func validate(input Fields, h Heartbeat, create bool, now time.Time) (Heartbeat, []string, error) {
	if create {
		h.Schedule = Schedule{Kind: periodSchedule, PeriodS: defaultPeriod, GraceS: defaultGrace}
	}
	names := make([]string, 0, len(input))
	for name := range input {
		if !slices.Contains(knownFields, name) {
			return Heartbeat{}, nil, &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "unknown request field"}
		}
		names = append(names, name)
	}
	slices.Sort(names)
	fields := httpx.FieldErrors{}
	decode := func(name string, value any) bool {
		raw, present := input[name]
		if !present {
			return false
		}
		if bytes.Equal(raw, []byte("null")) && name != "muted_until_ms" || json.Unmarshal(raw, value) != nil {
			invalid(fields, name, "invalid", "field has the wrong type")
			return false
		}
		return true
	}
	decode("name", &h.Name)
	kind := h.Kind
	if decode("schedule_kind", &kind) && kind != h.Kind {
		// Switching kinds drops the other kind's settings; the input then supplies the new ones.
		h.Kind, h.PeriodS, h.Cron, h.TimeZone = kind, 0, "", ""
		if kind == periodSchedule {
			h.PeriodS = defaultPeriod
		}
	}
	decode("period_s", &h.PeriodS)
	decode("cron", &h.Cron)
	decode("time_zone", &h.TimeZone)
	decode("grace_s", &h.GraceS)
	var mute *int64
	if decode("muted_until_ms", &mute) {
		h.MutedUntilMS = mute
		if mute != nil && (*mute <= now.UnixMilli() || *mute > now.Add(maxMute).UnixMilli()) {
			invalid(fields, "muted_until_ms", "out_of_range", "expected a future time within 365 days")
		}
	}
	h.Name = strings.TrimSpace(h.Name)
	if utf8.RuneCountInString(h.Name) > 80 {
		invalid(fields, "name", "too_long", "name exceeds 80 characters")
	} else if err := httpx.NameError(h.Name); err != nil {
		invalid(fields, "name", err.Code, err.Message)
	}
	h.Cron = strings.Join(strings.Fields(h.Cron), " ")
	validateSchedule(fields, h.Schedule, now)
	if len(fields) != 0 {
		return Heartbeat{}, nil, &httpx.Error{Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields", Fields: fields}
	}
	return h, names, nil
}

func validateSchedule(fields httpx.FieldErrors, s Schedule, now time.Time) {
	if s.GraceS < minSeconds || s.GraceS > maxSeconds {
		invalid(fields, "grace_s", "out_of_range", "expected 60 seconds to 31 days")
	}
	switch s.Kind {
	case periodSchedule:
		if s.PeriodS < minSeconds || s.PeriodS > maxSeconds {
			invalid(fields, "period_s", "out_of_range", "expected 60 seconds to 31 days")
		}
		if s.Cron != "" {
			invalid(fields, "cron", "not_allowed", "a period schedule has no cron expression")
		}
		if s.TimeZone != "" {
			invalid(fields, "time_zone", "not_allowed", "a period schedule has no time zone")
		}
	case cronSchedule:
		if s.PeriodS != 0 {
			invalid(fields, "period_s", "not_allowed", "a cron schedule has no period")
		}
		if err := httpx.TimeZoneError(s.TimeZone); err != nil || len(s.TimeZone) > 64 {
			invalid(fields, "time_zone", "invalid", "expected a time zone name")
			return
		}
		zone, _ := time.LoadLocation(s.TimeZone)
		schedule, err := jobs.Cron(s.Cron, zone)
		if err != nil || len(s.Cron) > 100 {
			invalid(fields, "cron", "invalid", "expected a five-field cron expression")
			return
		}
		if next := schedule.Next(now); next.IsZero() || next.After(now.AddDate(0, 0, 366)) {
			invalid(fields, "cron", "invalid", "the expression has no run within a year")
		}
	default:
		invalid(fields, "schedule_kind", "invalid", "expected period or cron")
	}
}

// scheduleChanged reports whether a patch moved the schedule or the grace, which restarts the deadline.
func scheduleChanged(before, after Schedule) bool { return before != after }
