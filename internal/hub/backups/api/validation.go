package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/backups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type body map[string]json.RawMessage

func (body) Validate() httpx.FieldErrors { return nil }

var requestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func badRequest() error {
	return &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid request"}
}

func decodeRequestID(r *http.Request) (*string, error) {
	value, err := decodeOptional[string](r, "request_id")
	if err == nil && value != nil && !requestID.MatchString(*value) {
		return nil, badRequest()
	}
	return value, err
}

func decodeOptional[T any](r *http.Request, key string) (*T, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, nil
	}
	object, err := httpx.Decode[body](r)
	if err != nil || len(object) == 0 {
		return nil, err
	}
	raw, ok := object[key]
	if !ok || len(object) != 1 {
		return nil, badRequest()
	}
	return nonNull[T](raw)
}

func nonNull[T any](raw json.RawMessage) (*T, error) {
	if raw == nil {
		return nil, nil
	}
	var value *T
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return nil, badRequest()
	}
	return value, nil
}

func decodePatch(r *http.Request) (backups.JobPatch, error) {
	object, err := httpx.Decode[body](r)
	if err != nil {
		return backups.JobPatch{}, err
	}
	var patch backups.JobPatch
	for key, raw := range object {
		switch key {
		case "enabled":
			patch.Enabled, err = nonNull[bool](raw)
		case "schedule":
			patch.Schedule, err = nonNull[string](raw)
		case "timeout_s":
			patch.TimeoutS, err = nonNull[int](raw)
		case "label":
			if patch.Label, err = nonNull[string](raw); err == nil {
				trimmed := strings.TrimSpace(*patch.Label)
				patch.Label = &trimmed
			}
		case "retention":
			patch.Retention, err = decodeRetention(raw)
		case "shrink_alert":
			patch.ShrinkAlert, err = nonNull[bool](raw)
		default:
			err = badRequest()
		}
		if err != nil {
			return backups.JobPatch{}, err
		}
	}
	return patch, nil
}

func decodeRetention(raw json.RawMessage) (*backups.Retention, error) {
	object, err := nonNull[body](raw)
	if err != nil || len(*object) != 4 {
		return nil, badRequest()
	}
	var value backups.Retention
	for key, target := range map[string]*int{"last": &value.Last, "daily": &value.Daily, "weekly": &value.Weekly, "monthly": &value.Monthly} {
		count, err := nonNull[int]((*object)[key])
		if err != nil || count == nil {
			return nil, badRequest()
		}
		*target = *count
	}
	return &value, nil
}
