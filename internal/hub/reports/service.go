package reports

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/sites"
)

// The periods and forms of a schedule.
const (
	Week    = "week"
	Month   = "month"
	Full    = "full"
	Summary = "summary"
)

const (
	maxSchedules = 20
	maxChannels  = 10
	maxSites     = 200
	maxLinkSites = 30 // a message holds 4096 characters, its link included
	pruneChunk   = 1000
)

// Service computes reports and sends them by schedule.
type Service struct {
	db     *db.DB
	clock  clock.Clock
	sites  *sites.Service
	sender *notify.Sender
	origin func() string
}

// New constructs the service of reports; origin is the hub's public address for links.
func New(d *db.DB, c clock.Clock, s *sites.Service, sender *notify.Sender, origin func() string) *Service {
	return &Service{db: d, clock: c, sites: s, sender: sender, origin: origin}
}

// Input is the body of a schedule.
type Input struct {
	Name string `json:"name"`
	Scope
	Period     string   `json:"period"`
	Hour       int      `json:"hour"`
	TimeZone   string   `json:"time_zone"`
	Lang       string   `json:"lang"`
	Form       string   `json:"form"`
	ChannelIDs []string `json:"channel_ids"`
	RID        *string  `json:"rid,omitempty"`
}

// Schedule is a report sent after each week or month (S21-SCH-1).
type Schedule struct {
	ID string `json:"id"`
	Input
	NextMS    int64 `json:"next_ms"`
	Created   int64 `json:"created"`
	Updated   int64 `json:"updated"`
	workspace string
}

func problem(code, message string) *httpx.FieldError {
	return &httpx.FieldError{Code: code, Message: message}
}

func oneOf(value string, allowed ...string) *httpx.FieldError {
	if !slices.Contains(allowed, value) {
		return problem("invalid", "expected "+strings.Join(allowed, " or "))
	}
	return nil
}

func listError(ids []string, most int) *httpx.FieldError {
	if len(ids) == 0 {
		return problem("required", "choose at least one")
	}
	if len(ids) > most {
		return problem("too_long", "too many are chosen")
	}
	if len(slices.Compact(slices.Sorted(slices.Values(ids)))) != len(ids) {
		return problem("invalid", "one is named twice")
	}
	return nil
}

// Check validates the sites of a report as far as it needs no database.
func (s Scope) Check(errs httpx.FieldErrors) {
	errs.Add("scope", oneOf(s.Scope, All, Group, Chosen))
	if s.Scope == Group && (s.GroupID == nil || *s.GroupID == "") {
		errs.Add("group_id", problem("required", "choose a group"))
	}
	if s.Scope == Chosen {
		errs.Add("site_ids", listError(s.SiteIDs, maxSites))
	}
}

// Validate checks everything that needs no database.
func (i Input) Validate() httpx.FieldErrors {
	errs := httpx.FieldErrors{}
	errs.Add("name", httpx.NameError(i.Name))
	i.Check(errs)
	errs.Add("period", oneOf(i.Period, Week, Month))
	if i.Hour < 0 || i.Hour > 23 {
		errs.Add("hour", problem("out_of_range", "expected 0 to 23"))
	}
	errs.Add("time_zone", httpx.TimeZoneError(i.TimeZone))
	errs.Add("lang", oneOf(i.Lang, "en", "ru"))
	errs.Add("form", oneOf(i.Form, Full, Summary))
	errs.Add("channel_ids", listError(i.ChannelIDs, maxChannels))
	errs.Add("rid", httpx.RIDError(i.RID))
	return errs
}

func fieldError(field string) error {
	return &httpx.Error{
		Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
		Fields: httpx.FieldErrors{field: {Code: "not_found", Message: "not in this workspace"}},
	}
}

// only drops the ids another scope left behind.
func (s Scope) only() Scope {
	if s.Scope != Group {
		s.GroupID = nil
	}
	if s.Scope != Chosen {
		s.SiteIDs = nil
	}
	return s
}

// checkKnown refuses a group, a site or a channel of another workspace.
func checkKnown(ctx context.Context, tx *db.Tx, ws string, scope Scope, channels []string) error {
	for field, ids := range map[string][]string{"group_id": groupIDs(scope.GroupID), "site_ids": scope.SiteIDs, "channel_ids": channels} {
		if known, err := allKnown(ctx, tx, ws, field, ids); err != nil {
			return err
		} else if !known {
			return fieldError(field)
		}
	}
	return nil
}

// save checks a schedule against the workspace and stores it.
func (s *Service) save(ctx context.Context, tx *db.Tx, out Schedule, actor, action string, in Input) error {
	in.Name, in.RID, in.Scope = strings.TrimSpace(in.Name), out.RID, in.only()
	if err := checkKnown(ctx, tx, out.workspace, in.Scope, in.ChannelIDs); err != nil {
		return err
	}
	loc, err := time.LoadLocation(in.TimeZone)
	if err != nil {
		return err
	}
	if out.NextMS, err = nextAfterChange(out, in, tx.Now(), loc); err != nil {
		return err
	}
	out.Input, out.Updated = in, tx.Now().UnixMilli()
	if err := putSchedule(ctx, tx, out); err != nil {
		return err
	}
	return audit(ctx, tx, out, actor, action)
}

func groupIDs(id *string) []string {
	if id == nil {
		return nil
	}
	return []string{*id}
}

type auditMeta struct {
	Name string `json:"name"`
}

func audit(ctx context.Context, tx *db.Tx, s Schedule, actor, action string) error {
	return access.Audit(ctx, tx, access.Entry{
		Actor: actor, Action: "reports." + action, WorkspaceID: &s.workspace, TargetType: "report_schedule", TargetID: s.ID,
		Meta: auditMeta{Name: s.Name},
	})
}

// Create adds a schedule and returns its id; a repeated request returns the first one.
func (s *Service) Create(ctx context.Context, tx *db.Tx, ws, actor string, in Input) (string, error) {
	if in.RID != nil {
		if id, err := scheduleByRID(ctx, tx, ws, in.RID); !errors.Is(err, db.ErrNotFound) {
			return id, err
		}
	}
	existing, err := listSchedules(ctx, tx, ws)
	if err != nil {
		return "", err
	}
	if len(existing) >= maxSchedules {
		return "", &httpx.Error{Status: http.StatusConflict, Code: "schedule_limit", Message: "the workspace has the most report schedules it may hold"}
	}
	out := Schedule{ID: db.NewID(s.clock), workspace: ws, Created: tx.Now().UnixMilli()}
	out.RID = in.RID
	return out.ID, s.save(ctx, tx, out, actor, "create", in)
}

// Update replaces a schedule.
func (s *Service) Update(ctx context.Context, tx *db.Tx, ws, actor, id string, in Input) error {
	out, err := readSchedule(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	return s.save(ctx, tx, out, actor, "update", in)
}

// Delete removes a schedule; what it has queued still goes out.
func (s *Service) Delete(ctx context.Context, tx *db.Tx, ws, actor, id string) error {
	out, err := readSchedule(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if err := deleteSchedule(ctx, tx, ws, id); err != nil {
		return err
	}
	return audit(ctx, tx, out, actor, "delete")
}

// List returns the workspace's schedules.
func (*Service) List(ctx context.Context, q db.Querier, ws string) ([]Schedule, error) {
	found, err := listSchedules(ctx, q, ws)
	return append([]Schedule{}, found...), err
}

// Get returns one schedule.
func (*Service) Get(ctx context.Context, q db.Querier, ws, id string) (Schedule, error) {
	return readSchedule(ctx, q, ws, id)
}

// SendNow sends the last whole period to the schedule's channels and leaves its own sending alone (S21-SCH-4).
func (s *Service) SendNow(ctx context.Context, tx *db.Tx, ws, actor, id string, rid *string) error {
	sc, err := readSchedule(ctx, tx, ws, id)
	if err != nil {
		return err
	}
	if sent, err := s.send(ctx, tx, sc, true, rid); err != nil || !sent {
		return err
	}
	return audit(ctx, tx, sc, actor, "send")
}

// Once is a report sent one time without a schedule (S21-SCH-5).
type Once struct {
	Scope
	From       string   `json:"from"`
	To         string   `json:"to"`
	TimeZone   string   `json:"time_zone"`
	Lang       string   `json:"lang"`
	Form       string   `json:"form"`
	ChannelIDs []string `json:"channel_ids"`
	RID        *string  `json:"rid"`
}

// Validate checks everything but the days, which the route reads as those of the shown report.
func (o Once) Validate() httpx.FieldErrors {
	errs := httpx.FieldErrors{}
	o.Check(errs)
	errs.Add("lang", oneOf(o.Lang, "en", "ru"))
	errs.Add("form", oneOf(o.Form, Full, Summary))
	errs.Add("channel_ids", listError(o.ChannelIDs, maxChannels))
	errs.Add("rid", httpx.RIDError(o.RID))
	return errs
}

// SendOnce sends the report of a period to channels under the workspace's name; a repeated request sends nothing more.
func (s *Service) SendOnce(ctx context.Context, tx *db.Tx, ws, actor string, o Once, p Period) error {
	scope := o.only()
	if err := checkKnown(ctx, tx, ws, scope, o.ChannelIDs); err != nil {
		return err
	}
	_, name, err := workspaceNames(ctx, tx, ws)
	if err != nil {
		return err
	}
	sc := Schedule{workspace: ws, Input: Input{Name: name, Scope: scope, TimeZone: o.TimeZone, Lang: o.Lang, Form: o.Form, ChannelIDs: o.ChannelIDs}}
	if sent, err := s.deliver(ctx, tx, sc, p, true, o.RID); err != nil || !sent {
		return err
	}
	return audit(ctx, tx, sc, actor, "send")
}

// link opens the report in the hub. Without a schedule it carries the sites, unless they are too many for a message.
func (s Schedule) link(r Report) string {
	query := url.Values{"from": {r.From}, "to": {r.To}}
	if s.ID != "" {
		return "schedule=" + s.ID + "&" + query.Encode()
	}
	query.Set("time_zone", s.TimeZone)
	if s.GroupID != nil {
		query.Set("group", *s.GroupID)
	} else if n := len(s.SiteIDs); n > 0 && n <= maxLinkSites {
		query.Set("sites", strings.Join(s.SiteIDs, ","))
	}
	return query.Encode()
}

// Run sends the reports that are due (the job of schedules, S21-SCH-2). One that fails does not hold the others.
func (s *Service) Run(ctx context.Context) error {
	due, err := dueSchedules(ctx, s.db.Reader(), s.clock.Now().UnixMilli())
	var failed []error
	for _, sc := range due {
		if err := s.db.Write(ctx, func(tx *db.Tx) error { return s.runOne(ctx, tx, sc) }); err != nil {
			slog.WarnContext(ctx, "report was not sent", "schedule", sc.ID, "error", err)
			failed = append(failed, err)
		}
	}
	return errors.Join(append(failed, err)...)
}

func (s *Service) runOne(ctx context.Context, tx *db.Tx, due Schedule) error {
	sc, err := readSchedule(ctx, tx, due.workspace, due.ID)
	if errors.Is(err, db.ErrNotFound) || err == nil && sc.NextMS > tx.Now().UnixMilli() {
		return nil // deleted, changed or sent since
	}
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(sc.TimeZone)
	if err != nil {
		return err
	}
	// After a stop the last hours before it are summed up by the hourly maintenance; the report waits for them.
	if whole, err := s.sites.Summed(ctx, tx, LastPeriod(sc.Period, tx.Now().In(loc)).To); err != nil || !whole {
		return err
	}
	if _, err := s.send(ctx, tx, sc, false, nil); err != nil {
		return err
	}
	return setNext(ctx, tx, sc.ID, nextSending(sc.Period, sc.Hour, tx.Now().In(loc)).UnixMilli())
}

// send queues the last whole period to the channels; false when it was sent before or no site is left to report on.
func (s *Service) send(ctx context.Context, tx *db.Tx, sc Schedule, manual bool, rid *string) (bool, error) {
	loc, err := time.LoadLocation(sc.TimeZone)
	if err != nil {
		return false, err
	}
	return s.deliver(ctx, tx, sc, LastPeriod(sc.Period, tx.Now().In(loc)), manual, rid)
}

// deliver queues the report of a period to the channels.
func (s *Service) deliver(ctx context.Context, tx *db.Tx, sc Schedule, period Period, manual bool, rid *string) (bool, error) {
	report, err := s.Build(ctx, tx, sc.workspace, sc.Scope, period)
	if err != nil {
		return false, err
	}
	if len(report.Sites) == 0 {
		if manual {
			return false, &httpx.Error{Status: http.StatusConflict, Code: "no_sites", Message: "the report has no sites"}
		}
		return false, nil
	}
	stored := alerting.Attachment{Data: json.RawMessage("null")}
	if sc.Form == Full {
		data, err := json.Marshal(report)
		if err != nil {
			return false, err
		}
		file, err := report.CSV()
		if err != nil {
			return false, err
		}
		stored = alerting.Attachment{Name: report.FileName(), CSV: string(file), Data: data}
	}
	id := db.NewID(s.clock)
	added, err := insertSending(ctx, tx, sc, id, report, manual, stored, rid)
	if err != nil || !added {
		return false, err
	}
	slug, _, err := workspaceNames(ctx, tx, sc.workspace)
	if err != nil {
		return false, err
	}
	title, body := report.Text(sc.Name, sc.Lang, period, sc.Form == Summary)
	message := notify.Message{
		Severity: alerting.Info, Title: title, Body: body, At: tx.Now(), Lang: sc.Lang,
		URL: strings.TrimRight(s.origin(), "/") + "/w/" + slug + "/reports?" + sc.link(report),
	}
	for _, channel := range sc.ChannelIDs {
		if err := s.sender.QueueReport(ctx, tx, sc.workspace, channel, id, message); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (s *Service) deleteChunks(ctx context.Context, query string, args ...any) error {
	for {
		var deleted int64
		err := s.db.WriteLow(ctx, func(tx *db.Tx) (err error) {
			deleted, err = deleteChunk(ctx, tx, query, append(slices.Clone(args), pruneChunk)...)
			return err
		})
		if err != nil || deleted < pruneChunk {
			return err
		}
	}
}

// Prune deletes the sent periods older than the delivery log keeps (S21-RET-1).
func (s *Service) Prune(ctx context.Context, cutoff time.Time) error {
	return s.deleteChunks(ctx, pruneSendings, cutoff.UnixMilli())
}

// Purge deletes the schedules and sent periods of a purged workspace.
func (s *Service) Purge(ctx context.Context, ws string) error {
	now := s.clock.Now().UnixMilli()
	return errors.Join(s.deleteChunks(ctx, purgeSendings, ws, now), s.deleteChunks(ctx, purgeSchedules, ws, now))
}
