package httpx

import "regexp"

var validRID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// RIDError checks the id a client gives a request so that a repeat of it changes nothing.
func RIDError(rid *string) *FieldError {
	if rid != nil && !validRID.MatchString(*rid) {
		return &FieldError{Code: "invalid", Message: "expected 1 to 64 letters, digits, dots, dashes or underscores"}
	}
	return nil
}
