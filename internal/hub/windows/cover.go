package windows

import (
	"cmp"
	"slices"
)

// Object names something a window or a run covers. A window names sites, servers, heartbeat monitors and groups;
// a run names sites, standalone SSL targets, servers and heartbeat monitors.
type Object struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// Object types.
const (
	Site      = "site"
	SSL       = "ssl"
	Server    = "server"
	Heartbeat = "heartbeat"
	Group     = "group"
)

// Span is a stretch of time in Unix milliseconds, its end not included.
type Span struct{ From, To int64 }

// Cover holds when the objects of one type were covered by runs.
type Cover struct {
	all     []Span
	objects map[string][]Span
}

// For returns the covered stretches of an object in order; none of them touch.
func (c Cover) For(id string) []Span {
	spans := slices.Concat(c.all, c.objects[id])
	slices.SortFunc(spans, func(a, b Span) int { return cmp.Compare(a.From, b.From) })
	var out []Span
	for _, s := range spans {
		if n := len(out); n > 0 && s.From <= out[n-1].To {
			out[n-1].To = max(out[n-1].To, s.To)
		} else {
			out = append(out, s)
		}
	}
	return out
}

// Overlap returns how much of a stretch the ordered spans cover, in milliseconds.
func Overlap(spans []Span, from, to int64) int64 {
	var total int64
	for _, s := range spans {
		total += max(0, min(s.To, to)-max(s.From, from))
	}
	return total
}
