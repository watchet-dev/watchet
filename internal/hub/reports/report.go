// Package reports tells how a workspace's sites did over a period: on a page, as CSV and by schedule to channels
// (Stage 21).
package reports

import (
	"bytes"
	"context"
	"encoding/csv"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/sites"
)

// The sites a report covers.
const (
	All    = "all"
	Group  = "group"
	Chosen = "chosen"
)

// Scope names the sites of a report.
type Scope struct {
	Scope   string   `json:"scope"`
	GroupID *string  `json:"group_id"`
	SiteIDs []string `json:"site_ids"`
}

func (s Scope) keeps(site sites.Site) bool {
	switch s.Scope {
	case Group:
		// The group of a schedule may be deleted: then it covers nothing, never everything.
		return s.GroupID != nil && site.GroupID != nil && *site.GroupID == *s.GroupID
	case Chosen:
		return slices.Contains(s.SiteIDs, site.ID)
	default:
		return true
	}
}

// Report is the uptime of sites over whole days of a time zone, both ends included (S21-REP-1).
type Report struct {
	From     string      `json:"from"`
	To       string      `json:"to"`
	TimeZone string      `json:"time_zone"`
	Uptime   *float64    `json:"uptime"` // of all sites together, by known time
	Sites    []sites.SLA `json:"sites"`
}

// Period is whole local days, the end not included.
type Period struct{ From, To time.Time }

// Days is the period of whole days of a zone from the first calendar day to the last one.
func Days(first, last time.Time, loc *time.Location) Period {
	return Period{
		From: clock.DayStart(first.Year(), first.Month(), first.Day(), loc),
		To:   clock.DayStart(last.Year(), last.Month(), last.Day()+1, loc),
	}
}

func (p Period) last() time.Time {
	return clock.DayStart(p.To.Year(), p.To.Month(), p.To.Day()-1, p.To.Location())
}

// Build computes the report of a period, the worst site first.
func (s *Service) Build(ctx context.Context, q db.Querier, ws string, scope Scope, p Period) (Report, error) {
	rows, err := s.sites.SLAs(ctx, q, ws, scope.keeps, p.From, p.To)
	if err != nil {
		return Report{}, err
	}
	var down, known int64
	for _, row := range rows {
		down += row.DownS
		known += row.KnownS
	}
	slices.SortStableFunc(rows, func(a, b sites.SLA) int {
		switch {
		case a.Uptime == nil || b.Uptime == nil:
			return boolOrder(a.Uptime == nil, b.Uptime == nil)
		case *a.Uptime < *b.Uptime:
			return -1
		case *a.Uptime > *b.Uptime:
			return 1
		}
		return 0
	})
	return Report{
		From: p.From.Format(time.DateOnly), To: p.last().Format(time.DateOnly), TimeZone: p.From.Location().String(),
		Uptime: sites.UptimePercent(down, known), Sites: rows,
	}, nil
}

func boolOrder(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}
	return 1
}

// FileName is the name of the report's CSV file.
func (r Report) FileName() string { return "uptime-" + r.From + "-" + r.To + ".csv" }

// CSV encodes the report for a spreadsheet (S21-REP-2).
func (r Report) CSV() ([]byte, error) {
	var out bytes.Buffer
	out.WriteString("\ufeff")
	w := csv.NewWriter(&out)
	w.UseCRLF = true
	if err := w.Write([]string{"site", "from", "to", "uptime_percent", "down_s", "maintenance_s", "no_data_s", "outages", "avg_latency_ms"}); err != nil {
		return nil, err
	}
	for _, s := range r.Sites {
		uptime, latency := "", ""
		if s.Uptime != nil {
			uptime = strconv.FormatFloat(*s.Uptime, 'f', 3, 64)
		}
		if s.AvgMS != nil {
			latency = strconv.FormatInt(*s.AvgMS, 10)
		}
		if err := w.Write([]string{
			safeCell(s.Name), r.From, r.To, uptime, strconv.FormatInt(s.DownS, 10), strconv.FormatInt(s.MaintenanceS, 10),
			strconv.FormatInt(s.NoDataS, 10), strconv.Itoa(s.Outages), latency,
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return out.Bytes(), w.Error()
}

// safeCell keeps a spreadsheet from running a name as a formula.
func safeCell(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r\n", rune(text[0])) {
		return "'" + text
	}
	return text
}
