package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

func (s *channelState) nextAvailable(now time.Time) time.Time {
	first := 0
	for first < len(s.attempts) && !s.attempts[first].Add(rateWindow).After(now) {
		first++
	}
	s.attempts = s.attempts[first:]
	if len(s.attempts) < rateLimit {
		return time.Time{}
	}
	return s.attempts[0].Add(rateWindow)
}

func (s *Sender) collapse(ctx context.Context, d delivery, next time.Time) error {
	return s.db.Write(ctx, func(tx *db.Tx) error {
		if d.event == "summary" {
			return delaySummary(ctx, tx, d, next)
		}
		skipped, err := skipDelivery(ctx, tx, d, "collapsed")
		if err != nil || !skipped {
			return err
		}
		id, m, err := readSummary(ctx, tx, d)
		if err != nil {
			return err
		}
		if id == "" {
			m = Message{
				Title: "More alerts", Event: "summary", At: tx.Now(),
				Fields: make(map[string]string, 2),
			}
		}
		body, err := addSummaryTitle(m, d.title)
		if err != nil {
			return err
		}
		if id != "" {
			return updateSummary(ctx, tx, d, id, body)
		}
		return insertStandalone(ctx, tx, delivery{
			id: db.NewID(s.clock), workspaceID: d.workspaceID, channelID: d.channelID,
			event: m.Event, title: m.Title, body: body,
		}, next)
	})
}

func addSummaryTitle(m Message, title string) (string, error) {
	const (
		countKey = "collapsed_count"
		titleKey = "listed_count"
	)
	if m.Fields == nil {
		m.Fields = make(map[string]string, 2)
	}
	count, _ := strconv.Atoi(m.Fields[countKey])
	listed, _ := strconv.Atoi(m.Fields[titleKey])
	titles := strings.TrimSuffix(strings.TrimPrefix(m.Body, summaryPrefix(count)), summaryRemainder(count-listed))
	count++
	setBody := func(list string, n int) {
		m.Body = summaryPrefix(count) + list + summaryRemainder(count-n)
		m.Fields[countKey] = strconv.Itoa(count)
		m.Fields[titleKey] = strconv.Itoa(n)
	}
	// Keep the first ten complete titles that fit in the summary's JSON field.
	if listed < 10 && listed == count-1 {
		list := title
		if listed > 0 {
			list = titles + ", " + title
		}
		setBody(list, listed+1)
		body, err := json.Marshal(m)
		if err != nil || len(body) <= 4096 {
			return string(body), err
		}
	}
	setBody(titles, listed)
	body, err := json.Marshal(m)
	return string(body), err
}

func summaryPrefix(count int) string { return fmt.Sprintf("%d more alerts: ", count) }

func summaryRemainder(count int) string {
	if count <= 0 {
		return ""
	}
	return fmt.Sprintf(" (+%d)", count)
}
