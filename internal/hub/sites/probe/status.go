// Package probe checks HTTP endpoints and represents certificate observations.
package probe

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type statusRange struct{ first, last int }

// StatusSet is the union of the expected status codes and ranges.
type StatusSet struct{ ranges []statusRange }

// ParseStatusSet parses up to ten HTTP status codes or inclusive ranges.
func ParseStatusSet(value string) (StatusSet, error) {
	if len(value) > 100 {
		return StatusSet{}, errors.New("status set exceeds 100 bytes")
	}
	items := strings.Split(value, ",")
	if len(items) > 10 {
		return StatusSet{}, errors.New("status set has more than ten items")
	}
	set := StatusSet{ranges: make([]statusRange, 0, len(items))}
	for i, item := range items {
		first, last, span := strings.Cut(strings.TrimSpace(item), "-")
		lo, ok := statusCode(first)
		hi, valid := lo, ok
		if span {
			hi, valid = statusCode(last)
		}
		if !ok || !valid || hi < lo {
			return StatusSet{}, fmt.Errorf("invalid status item %d", i+1)
		}
		set.ranges = append(set.ranges, statusRange{lo, hi})
	}
	return set, nil
}

func statusCode(raw string) (int, bool) {
	if len(raw) != 3 || raw[0] < '1' || raw[0] > '5' || raw[1] < '0' || raw[1] > '9' || raw[2] < '0' || raw[2] > '9' {
		return 0, false
	}
	return int(raw[0]-'0')*100 + int(raw[1]-'0')*10 + int(raw[2]-'0'), true
}

// Contains reports whether code is one of the expected statuses.
func (s StatusSet) Contains(code int) bool {
	for _, r := range s.ranges {
		if code >= r.first && code <= r.last {
			return true
		}
	}
	return false
}

func (s StatusSet) String() string {
	items := make([]string, 0, len(s.ranges))
	for _, r := range s.ranges {
		item := strconv.Itoa(r.first)
		if r.last != r.first {
			item += "-" + strconv.Itoa(r.last)
		}
		items = append(items, item)
	}
	return strings.Join(items, ",")
}
