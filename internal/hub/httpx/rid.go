package httpx

import (
	"encoding/json"
	"net/http"
	"regexp"
)

var validRID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// RIDError checks the id a client gives a request so that a repeat of it changes nothing.
func RIDError(rid *string) *FieldError {
	if rid != nil && !validRID.MatchString(*rid) {
		return &FieldError{Code: "invalid", Message: "expected 1 to 64 letters, digits, dots, dashes or underscores"}
	}
	return nil
}

// TakeRID takes the request id out of the fields of a create, whose other fields its module checks (S0-HTTP-20).
func TakeRID[M ~map[string]json.RawMessage](input M) (*string, error) {
	raw, present := input["rid"]
	if !present {
		return nil, nil
	}
	delete(input, "rid")
	var rid *string
	problem := &FieldError{Code: "invalid", Message: "field has the wrong type"}
	if json.Unmarshal(raw, &rid) == nil {
		problem = RIDError(rid)
	}
	if problem != nil {
		return nil, &Error{
			Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields", Fields: FieldErrors{"rid": *problem},
		}
	}
	return rid, nil
}
