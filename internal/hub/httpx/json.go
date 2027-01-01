package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strconv"
	"time"
)

// DropBody gives the client one second to finish the body of a request that is refused before its body was read. The
// server reads the rest of a body before it sends the answer, so one that never comes would keep the refused request
// open until the read timeout.
func DropBody(w http.ResponseWriter, now time.Time) {
	_ = http.NewResponseController(w).SetReadDeadline(now.Add(time.Second))
}

// FieldError describes one invalid request field.
type FieldError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// FieldErrors lists field errors by JSON field name.
type FieldErrors map[string]FieldError

// Error represents an application error safe to render to the client.
type Error struct {
	Status        int
	Code, Message string
	Fields        FieldErrors
	RetryAfter    time.Duration
	Authenticate  string
	AgentTimeout  *AgentTimeoutDetails
}

func (e *Error) Error() string { return e.Message }

func (e *Error) renderable() bool {
	return e.Status < 500 || e.Status == http.StatusServiceUnavailable ||
		e.Status == http.StatusBadGateway && e.Code == "telegram_unreachable" ||
		e.Status == http.StatusInsufficientStorage && (e.Code == "storage_quota" || e.Code == "storage_reserve" || e.Code == "target_full") ||
		e.Status == http.StatusGatewayTimeout && (e.Code == "agent_timeout" && e.AgentTimeout != nil ||
			e.Code == "check_timeout" && e.AgentTimeout == nil && len(e.Fields) == 0)
}

// AgentTimeoutDetails identifies the submitted command when the HTTP wait expires.
type AgentTimeoutDetails struct {
	CommandID string `json:"command_id,omitempty"`
}

type errorBody struct {
	Code    string               `json:"code"`
	Message string               `json:"message"`
	Fields  FieldErrors          `json:"fields,omitempty"`
	Details *AgentTimeoutDetails `json:"details,omitempty"`
	ID      string               `json:"request_id"`
}

func badRequest() *Error    { return &Error{Status: 400, Code: "bad_request", Message: "invalid request"} }
func notFound() *Error      { return &Error{Status: 404, Code: "not_found", Message: "not found"} }
func internalError() *Error { return &Error{Status: 500, Code: "internal", Message: "internal error"} }

func unauthenticated() *Error {
	return &Error{Status: 401, Code: "unauthenticated", Message: "authentication required"}
}

func tooLarge() *Error {
	return &Error{Status: 413, Code: "payload_too_large", Message: "request body is too large"}
}

func retrySeconds(after time.Duration) string {
	seconds := int64(after / time.Second)
	if after%time.Second > 0 {
		seconds++
	}
	return strconv.FormatInt(seconds, 10)
}

// JSON writes a JSON response with the given status.
func JSON(w http.ResponseWriter, status int, v any) error {
	if rw, ok := w.(*responseWriter); ok && rw.shape != nil && status < 300 {
		rw.shape(reflect.TypeOf(v))
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, err = w.Write(append(data, '\n'))
	return err
}

func unsafe(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

func limitBody(w http.ResponseWriter, r *http.Request, limit int64, raw bool, now time.Time) error {
	if r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	if !raw && unsafe(r.Method) && r.ContentLength != 0 {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			if r.ContentLength > 0 {
				return unsupportedMedia()
			}
			// Whether a body of unknown length is empty shows only when it ends, and no limit on requests in work
			// applies yet.
			DropBody(w, now)
			var probe [1]byte
			n, err := io.ReadFull(r.Body, probe[:])
			_ = http.NewResponseController(w).SetReadDeadline(now.Add(readTimeout))
			if n > 0 {
				return unsupportedMedia()
			}
			if !errors.Is(err, io.EOF) {
				return badRequest()
			}
		}
	}
	if r.ContentLength > limit {
		return tooLarge()
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	return nil
}

func unsupportedMedia() *Error {
	return &Error{Status: 415, Code: "unsupported_media_type", Message: "expected application/json"}
}

// Decode accepts one validated JSON object.
func Decode[T interface{ Validate() FieldErrors }](r *http.Request) (T, error) {
	var value T
	if record, ok := r.Context().Value(shapeKey{}).(func(reflect.Type)); ok {
		record(reflect.TypeFor[T]())
	}
	err := decode(r, &value, func() FieldErrors { return value.Validate() })
	return value, err
}

// DecodeInto validates a request using a destination with preset validation dependencies.
func DecodeInto(r *http.Request, value interface{ Validate() FieldErrors }) error {
	return decode(r, value, value.Validate)
}

func decode(r *http.Request, value any, validate func() FieldErrors) error {
	if r.Body == nil {
		return badRequest()
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return tooLarge()
		}
		return badRequest()
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' || !json.Valid(data) {
		return badRequest()
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		var wrongType *json.UnmarshalTypeError
		if errors.As(err, &wrongType) && wrongType.Field != "" {
			return &Error{Status: 400, Code: "validation", Message: "invalid fields", Fields: FieldErrors{
				wrongType.Field: {Code: "invalid", Message: "invalid JSON type"},
			}}
		}
		return badRequest()
	}
	if fields := validate(); len(fields) > 0 {
		return &Error{Status: 400, Code: "validation", Message: "invalid fields", Fields: fields}
	}
	return nil
}
