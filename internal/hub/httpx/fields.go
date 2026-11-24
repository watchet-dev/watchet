package httpx

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// NameError validates the normalized name of a user or workspace.
func NameError(name string) *FieldError {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return &FieldError{Code: "required", Message: "name is required"}
	case utf8.RuneCountInString(name) > 80:
		return &FieldError{Code: "too_long", Message: "name exceeds 80 characters"}
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		return &FieldError{Code: "invalid", Message: "name contains a control character"}
	default:
		return nil
	}
}

// LanguageError validates a supported display language.
func LanguageError(lang string) *FieldError {
	if lang != "en" && lang != "ru" {
		return &FieldError{Code: "invalid", Message: "expected en or ru"}
	}
	return nil
}

// TimeZoneError validates a named time zone that is portable across hosts.
func TimeZoneError(tz string) *FieldError {
	if tz != "" && tz != "Local" {
		if _, err := time.LoadLocation(tz); err == nil {
			return nil
		}
	}
	return &FieldError{Code: "invalid", Message: "expected a time zone name"}
}

// PasswordError validates an unmodified new password.
func PasswordError(password string) *FieldError {
	switch n := utf8.RuneCountInString(password); {
	case strings.TrimSpace(password) == "":
		return &FieldError{Code: "required", Message: "password is required"}
	case n < 10:
		return &FieldError{Code: "too_short", Message: "password needs at least 10 characters"}
	case n > 256:
		return &FieldError{Code: "too_long", Message: "password exceeds 256 characters"}
	default:
		return nil
	}
}

var validSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// SlugError validates an explicitly supplied workspace slug.
func SlugError(slug string) *FieldError {
	if len(slug) < 2 || len(slug) > 40 || !validSlug.MatchString(slug) {
		return &FieldError{Code: "invalid", Message: "expected 2 to 40 lowercase letters, digits or single hyphens"}
	}
	return nil
}

// Add records a field error when its validator found one.
func (f FieldErrors) Add(field string, err *FieldError) {
	if err != nil {
		f[field] = *err
	}
}
