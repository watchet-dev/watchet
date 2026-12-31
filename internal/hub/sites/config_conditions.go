package sites

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/sites/probe"
)

const (
	maxConditions = 10
	// maxConditionText bounds the name and the value of a condition, maxConditionBytes the stored JSON of all
	// (S23-VAL-1).
	maxConditionText  = 200
	maxConditionBytes = 8192
)

// conditionOps are the comparisons each part of the response takes (S23-VAL-1).
var conditionOps = map[string][]string{
	probe.FromJSON: {
		probe.OpEquals, probe.OpNotEquals, probe.OpContains, probe.OpExists, probe.OpNotExists, probe.OpGreater, probe.OpLess,
	},
	probe.FromHeader: {probe.OpEquals, probe.OpContains, probe.OpExists, probe.OpNotExists},
	probe.FromBody:   {probe.OpContains, probe.OpNotContains},
}

// validateConditions checks the conditions and brings each to its stored form. An error names its condition, so that the
// form shows it there.
func validateConditions(conditions []probe.Condition, method string, fields httpx.FieldErrors) {
	if len(conditions) > maxConditions {
		addField(fields, "conditions", "too_long", "expected at most 10 conditions")
		return
	}
	for i := range conditions {
		if field, code, message := checkCondition(&conditions[i], method); code != "" {
			addField(fields, "conditions."+strconv.Itoa(i)+"."+field, code, message)
		}
	}
	if encoded, err := encodeConditions(conditions); err != nil || len(encoded) > maxConditionBytes {
		addField(fields, "conditions", "too_long", "the conditions exceed 8192 bytes")
	}
}

func checkCondition(c *probe.Condition, method string) (field, code, message string) {
	ops, known := conditionOps[c.Source]
	switch {
	case !known:
		return "source", "invalid", "expected json, header or body"
	case method == http.MethodHead && c.Source != probe.FromHeader:
		return "source", "not_allowed", "a HEAD response has headers only"
	case !slices.Contains(ops, c.Op):
		return "op", "invalid", "this part of the response has no such comparison"
	}
	if code, message := checkConditionName(c); code != "" {
		return "name", code, message
	}
	if code, message := checkConditionValue(c); code != "" {
		return "value", code, message
	}
	return "", "", ""
}

func checkConditionName(c *probe.Condition) (code, message string) {
	c.Name = strings.TrimSpace(c.Name)
	switch {
	case c.Source == probe.FromBody && c.Name != "":
		return "not_allowed", "a body condition has no name"
	case c.Source == probe.FromBody:
		return "", ""
	case c.Name == "":
		return "required", "expected a path or a header name"
	case len(c.Name) > maxConditionText:
		return "too_long", "expected at most 200 bytes"
	case c.Source == probe.FromHeader && !headerName(c.Name):
		return "invalid", "expected a header name"
	case c.Source == probe.FromHeader:
		return "", ""
	}
	path, err := probe.ParsePath(c.Name)
	if err != nil {
		return "invalid", err.Error()
	}
	c.Name = path.String()
	if len(c.Name) > maxConditionText {
		return "too_long", "expected at most 200 bytes"
	}
	return "", ""
}

func checkConditionValue(c *probe.Condition) (code, message string) {
	number := c.Op == probe.OpGreater || c.Op == probe.OpLess
	if number || c.Source == probe.FromHeader {
		c.Value = strings.TrimSpace(c.Value)
	}
	_, isNumber := probe.ParseNumber(c.Value)
	switch {
	case c.Op == probe.OpExists || c.Op == probe.OpNotExists:
		if c.Value != "" {
			return "not_allowed", "this comparison takes no value"
		}
	case c.Value == "" && (c.Source != probe.FromJSON || c.Op != probe.OpEquals && c.Op != probe.OpNotEquals):
		return "required", "expected a value"
	case len(c.Value) > maxConditionText:
		return "too_long", "expected at most 200 bytes"
	case number && !isNumber:
		return "invalid", "expected a number"
	}
	return "", ""
}

func encodeConditions(conditions []probe.Condition) (string, error) {
	encoded, err := json.Marshal(append([]probe.Condition{}, conditions...))
	return string(encoded), err
}
