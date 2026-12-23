package reports

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/sites"
)

func TestS21_SCH_3_TextOfAReport(t *testing.T) {
	t.Parallel()
	share := func(v float64) *float64 { return &v }
	r := Report{Uptime: share(99.95), Sites: []sites.SLA{
		{Name: "A", Uptime: share(98.5), DownS: 90061, Outages: 2},
		{Name: "B", Uptime: share(99), DownS: 60},
		{Name: "C", Uptime: share(99.1), DownS: 60},
		{Name: "D", Uptime: share(99.2), DownS: 60},
		{Name: "E", Uptime: share(100)},
		{Name: "F"},
	}}
	p := LastPeriod(Month, time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC))
	title, body := r.Text("Clients", "en", p, false)
	if title != "Uptime report: Clients, 1 Dec 2025 to 31 Dec 2025" ||
		body != "Uptime of all sites: 99.95%\nA: 98.5%, down 1 d 1 h 2 min, outages: 2\nB: 99%, down 1 min\nC: 99.1%, down 1 min\nD: 99.2%, down 1 min\nE: 100%\nF: no data" {
		t.Errorf("full: %q\n%s", title, body)
	}
	if _, body = r.Text("Clients", "ru", p, true); body != "Доступность всех сайтов: 99,95 %\nA: 98,5 %, простой 1 д 1 ч 2 мин, сбоев: 2\nB: 99 %, простой 1 мин\nC: 99,1 %, простой 1 мин" {
		t.Errorf("summary: %s", body)
	}
	for want, quiet := range map[string]Report{
		"Uptime of all sites: 100%\nNo site was down.": {Uptime: share(100), Sites: []sites.SLA{{Name: "E", Uptime: share(100)}}},
		"Uptime of all sites: no data":                 {Sites: []sites.SLA{{Name: "F"}}},
	} {
		if _, body = quiet.Text("Clients", "en", p, true); body != want {
			t.Errorf("summary without downtime: %q, want %q", body, want)
		}
	}
	for i := range 100 {
		r.Sites = append(r.Sites, sites.SLA{Name: fmt.Sprint("Site ", i), Uptime: share(100)})
	}
	title, body = r.Text("Clients", "en", p, false)
	lines := strings.Split(body, "\n")
	if n := len([]rune(title + body)); n > 960 || lines[len(lines)-1] != fmt.Sprintf("%d more in the full report", 106-(len(lines)-2)) {
		t.Errorf("a long list: %d characters, last line %q of %d", n, lines[len(lines)-1], len(lines))
	}
}

func TestS21_SCH_1_LastPeriod(t *testing.T) {
	t.Parallel()
	for at, want := range map[string]string{
		"2026-01-05": "2025-12-29 2026-01-04", "2026-01-04": "2025-12-22 2025-12-28", // a Monday and the Sunday before it
	} {
		day, _ := time.Parse(time.DateOnly, at)
		p := LastPeriod(Week, day)
		if got := p.From.Format(time.DateOnly) + " " + p.last().Format(time.DateOnly); got != want {
			t.Errorf("%s: %s, want %s", at, got, want)
		}
	}
	santiago, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	// Summer time began at midnight on the last day of this week.
	p := LastPeriod(Week, time.Date(2026, 9, 7, 9, 0, 0, 0, santiago))
	if got := p.From.Format(time.DateOnly) + " " + p.last().Format(time.DateOnly); got != "2026-08-31 2026-09-06" {
		t.Errorf("a week that ends without a midnight: %s", got)
	}
	if at := hourOf(2026, 9, 6, 0, santiago); at.Format("2006-01-02 15") != "2026-09-06 01" {
		t.Errorf("midnight of a day without one: %s", at)
	}
}
