package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The part of the response a condition looks at.
const (
	FromJSON   = "json"
	FromHeader = "header"
	FromBody   = "body"
)

// The comparisons of a condition; S23-VAL-1 says which part of the response takes which.
const (
	OpEquals      = "equals"
	OpNotEquals   = "not_equals"
	OpContains    = "contains"
	OpNotContains = "not_contains"
	OpExists      = "exists"
	OpNotExists   = "not_exists"
	OpGreater     = "greater"
	OpLess        = "less"
)

const (
	// maxBody is how much of a response a check reads (S2-PRB-4, S23-CHK-2).
	maxBody = 1 << 20

	notJSON      = "http: response is not JSON"
	bodyTooLarge = "http: response over 1 MiB"
)

// Condition is one rule the response must meet: a JSON field, a header or the body against a value (S23-VAL-1).
type Condition struct {
	Source string `json:"source"`
	Name   string `json:"name"` // path of the field, name of the header, empty for the body
	Op     string `json:"op"`
	Value  string `json:"value"`
}

// checkConditions returns the reason of the first condition that is not met, "" when all hold. A reason never holds a
// received value nor the expected one, which for some comparisons is the same text (S23-SEC-1). The timeout of the
// check ends them too (S23-CHK-1). body is what was read, one byte over maxBody when the response is longer.
func checkConditions(ctx context.Context, conditions []Condition, headers http.Header, body []byte) string {
	long := len(body) > maxBody
	body = body[:min(len(body), maxBody)]
	var doc []byte
	for i, c := range conditions {
		if err := ctx.Err(); err != nil {
			return errorText(ctx, err)
		}
		met := false
		switch c.Source {
		case FromHeader:
			met = c.meetsHeader(headers)
		case FromBody:
			found := bytes.Contains(body, []byte(c.Value))
			if !found && long {
				return bodyTooLarge
			}
			met = found == (c.Op == OpContains)
		case FromJSON:
			if long {
				return bodyTooLarge
			}
			if doc == nil {
				doc = bytes.TrimPrefix(body, []byte("\ufeff"))
				if !json.Valid(doc) {
					return notJSON
				}
			}
			met = c.meetsJSON(ctx, doc)
		}
		if err := ctx.Err(); err != nil && !met {
			return errorText(ctx, err)
		}
		if !met {
			return c.reason(i + 1)
		}
	}
	return ""
}

// readsBody reports whether a condition needs the body of the response.
func (c Condition) readsBody() bool { return c.Source != FromHeader }

func (c Condition) reason(number int) string {
	if c.Source == FromBody {
		return fmt.Sprintf("condition %d not met: body %s", number, c.Op)
	}
	return fmt.Sprintf("condition %d not met: %s %s %s", number, c.Source, c.Name, c.Op)
}

func (c Condition) meetsHeader(headers http.Header) bool {
	values := headers.Values(c.Name)
	switch c.Op {
	case OpExists:
		return len(values) > 0
	case OpNotExists:
		return len(values) == 0
	case OpEquals:
		return slices.Contains(values, c.Value)
	case OpContains:
		return slices.ContainsFunc(values, func(value string) bool { return strings.Contains(value, c.Value) })
	default:
		return false
	}
}

func (c Condition) meetsJSON(ctx context.Context, doc []byte) bool {
	path, err := ParsePath(c.Name)
	if err != nil {
		return false
	}
	field := path.find(doc)
	if field == nil || c.Op == OpExists || c.Op == OpNotExists {
		return (field == nil) == (c.Op == OpNotExists)
	}
	switch c.Op {
	case OpEquals:
		return fieldEquals(field, c.Value)
	case OpNotEquals:
		return !fieldEquals(field, c.Value)
	case OpContains:
		if field[0] == '[' {
			return hasElement(ctx, field, c.Value)
		}
		text, _ := fieldText(field)
		return strings.Contains(text, c.Value)
	case OpGreater, OpLess:
		text, _ := fieldText(field)
		got, isNumber := ParseNumber(text)
		limit, valid := ParseNumber(c.Value)
		return isNumber && valid && (c.Op == OpGreater && got > limit || c.Op == OpLess && got < limit)
	default:
		return false
	}
}

// fieldText is the text a field is compared by; an object and an array have none.
func fieldText(field []byte) (string, bool) {
	switch field[0] {
	case '{', '[':
		return "", false
	case '"':
		var text string
		err := json.Unmarshal(field, &text)
		return text, err == nil
	default:
		return string(field), true
	}
}

func fieldEquals(field []byte, want string) bool {
	text, scalar := fieldText(field)
	return scalar && (text == want || field[0] != '"' && sameNumber(text, want))
}

// hasElement looks for an element equal to want. An array may have half a million of them, so the costly comparison of
// numbers runs only for two that can be equal, and the end of the check is looked at on the way (S23-CHK-4).
func hasElement(ctx context.Context, array []byte, want string) bool {
	limit, number := ParseNumber(want)
	s := scan{doc: array, at: 1}
	for n := 1; s.next(']'); n++ {
		if n%4096 == 0 && ctx.Err() != nil {
			return false
		}
		element := s.value(nil)
		switch first := element[0]; {
		case first == '"':
			same := string(element[1:len(element)-1]) == want
			if bytes.IndexByte(element, '\\') >= 0 {
				same = fieldEquals(element, want)
			}
			if same {
				return true
			}
		case first == '{' || first == '[':
		case string(element) == want:
			return true
		case number && (first == '-' || first >= '0' && first <= '9'):
			if value, _ := strconv.ParseFloat(string(element), 64); value == limit && sameNumber(string(element), want) {
				return true
			}
		}
	}
	return false
}

var (
	decimal = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][+-]?\d+)?$`)
	whole   = regexp.MustCompile(`^-?\d+$`)
)

// ParseNumber reads a decimal number as JSON writes it.
func ParseNumber(text string) (float64, bool) {
	if !decimal.MatchString(text) {
		return 0, false
	}
	value, _ := strconv.ParseFloat(text, 64) // out of range is an infinity, which compares as it should
	return value, true
}

// sameNumber compares whole numbers by their digits, since a long identifier loses its last ones as a float.
func sameNumber(a, b string) bool {
	if whole.MatchString(a) && whole.MatchString(b) {
		return digits(a) == digits(b)
	}
	x, isNumber := ParseNumber(a)
	y, valid := ParseNumber(b)
	return isNumber && valid && !math.IsInf(x, 0) && x == y
}

func digits(text string) string {
	unsigned := strings.TrimLeft(strings.TrimPrefix(text, "-"), "0")
	if unsigned != "" && text[0] == '-' {
		return "-" + unsigned
	}
	return unsigned
}
