package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/db"
)

// The rate limit of a channel (S1-OUT-6): messages about one object take at most sourceLimit of a window, so an
// object that keeps changing state cannot push the alerts about others into the summary.
const (
	rateLimit   = 20
	sourceLimit = 10
	rateWindow  = time.Minute
)

// sentAttempt is one send of a channel; source is the object of its message, "" for none.
type sentAttempt struct {
	at     time.Time
	source string
}

// nextAvailable is when the channel may send a message about source again, zero for now.
func (s *channelState) nextAvailable(now time.Time, source string) time.Time {
	first := 0
	for first < len(s.attempts) && !s.attempts[first].at.Add(rateWindow).After(now) {
		first++
	}
	s.attempts = s.attempts[first:]
	if len(s.attempts) >= rateLimit {
		return s.attempts[0].at.Add(rateWindow)
	}
	if source == "" {
		return time.Time{}
	}
	var same []time.Time
	for _, a := range s.attempts {
		if a.source == source {
			same = append(same, a.at)
		}
	}
	if len(same) < sourceLimit {
		return time.Time{}
	}
	return same[len(same)-sourceLimit].Add(rateWindow)
}

// collapse folds a message about source into the channel's waiting summary, which goes out at next.
func (s *Sender) collapse(ctx context.Context, d delivery, source string, next time.Time) error {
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
			ch, err := readChannel(ctx, tx, d.workspaceID, *d.channelID)
			if err != nil {
				return err
			}
			l := alerttext.New(ch.lang, ch.tz)
			m = Message{
				Title: l.SummaryTitle(), Event: "summary", At: tx.Now(), Lang: l.Lang(),
				Fields: make(map[string]string, 2), About: source,
			}
		} else if m.About != source {
			m.About = ""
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
	summaryPrefix := alerttext.New(m.Lang, "").SummaryPrefix
	if m.Lang == "" {
		// A summary queued before channels had a language keeps its wording.
		summaryPrefix = func(count int) string { return fmt.Sprintf("%d more alerts: ", count) }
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

func summaryRemainder(count int) string {
	if count <= 0 {
		return ""
	}
	return fmt.Sprintf(" (+%d)", count)
}
