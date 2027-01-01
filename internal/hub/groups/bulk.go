package groups

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// Bulk actions (S17-BLK-2).
const (
	Move   = "move"
	Pause  = "pause"
	Resume = "resume"
	Mute   = "mute"
	Unmute = "unmute"
	Delete = "delete"
)

// MaxBulk is the number of items one bulk request may name (S17-BLK-1).
const MaxBulk = 100

const maxMute = 365 * 24 * time.Hour

// Request is the body of a bulk route.
type Request struct {
	Action       string          `json:"action"`
	IDs          []string        `json:"ids"`
	GroupID      json.RawMessage `json:"group_id"`
	MutedUntilMS *int64          `json:"muted_until_ms"`
}

// Validate leaves the checks to Check, which knows the type's actions.
func (Request) Validate() httpx.FieldErrors { return nil }

// Bulk is a checked bulk request: Group is the target of a move, MutedUntilMS the end of a mute (nil to unmute).
type Bulk struct {
	Action       string
	IDs          []string
	Group        *string
	MutedUntilMS *int64
}

// Check validates a request against the actions of its type; a move's group must be in the workspace.
func Check(ctx context.Context, q db.Querier, ws string, req Request, now time.Time, actions ...string) (Bulk, error) {
	if req.Action == Delete {
		if err := access.MayDelete(ctx); err != nil {
			return Bulk{}, err
		}
	}
	bad := &httpx.Error{Status: http.StatusBadRequest, Code: "bad_request", Message: "invalid bulk request"}
	if !slices.Contains(actions, req.Action) || len(req.IDs) == 0 || len(req.IDs) > MaxBulk ||
		req.GroupID != nil && req.Action != Move || req.MutedUntilMS != nil && req.Action != Mute {
		return Bulk{}, bad
	}
	seen := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if id == "" || len(id) > 64 || seen[id] {
			return Bulk{}, bad
		}
		seen[id] = true
	}
	b := Bulk{Action: req.Action, IDs: req.IDs}
	fields := httpx.FieldErrors{}
	switch req.Action {
	case Move:
		if req.GroupID == nil {
			fields["group_id"] = httpx.FieldError{Code: "required", Message: "group_id is required"}
			break
		}
		group, problem, err := field(ctx, q, ws, req.GroupID)
		if err != nil {
			return Bulk{}, err
		}
		fields.Add("group_id", problem)
		b.Group = group
	case Mute:
		until := req.MutedUntilMS
		if until == nil || *until <= now.UnixMilli() || *until > now.Add(maxMute).UnixMilli() {
			fields["muted_until_ms"] = httpx.FieldError{Code: "out_of_range", Message: "expected a future time within 365 days"}
		}
		b.MutedUntilMS = until
	}
	if len(fields) != 0 {
		return Bulk{}, &httpx.Error{Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields", Fields: fields}
	}
	return b, nil
}

// Result is the outcome of one item; Error is set when it failed.
type Result struct {
	ID    string     `json:"id"`
	OK    bool       `json:"ok"`
	Error *ItemError `json:"error,omitempty"`
}

// ItemError is the code and message the single-item route would have answered.
type ItemError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Run applies fn to each id in its own write transaction, in order (S17-BLK-3). An item's own failure is kept in
// its result; any other error, such as a failed write or a cancelled request, stops the run.
func Run(ctx context.Context, d *db.DB, ids []string, fn func(context.Context, *db.Tx, string) error) ([]Result, error) {
	results := make([]Result, 0, len(ids))
	for _, id := range ids {
		err := d.Write(ctx, func(tx *db.Tx) error { return fn(ctx, tx, id) })
		if err == nil {
			results = append(results, Result{ID: id, OK: true})
			continue
		}
		problem := itemError(err)
		if problem == nil {
			return nil, err
		}
		results = append(results, Result{ID: id, Error: problem})
	}
	return results, nil
}

// Respond writes the results of a bulk request.
func Respond(w http.ResponseWriter, results []Result) error {
	return httpx.JSON(w, http.StatusOK, struct {
		Results []Result `json:"results"`
	}{results})
}

func itemError(err error) *ItemError {
	if errors.Is(err, db.ErrNotFound) {
		return &ItemError{Code: "not_found", Message: "not found"}
	}
	var fault *access.Fault
	if errors.As(err, &fault) {
		return &ItemError{Code: fault.Code, Message: fault.Message}
	}
	var problem *httpx.Error
	if !errors.As(err, &problem) || problem.Status >= http.StatusInternalServerError {
		return nil
	}
	if problem.Code == "validation" && len(problem.Fields) == 1 {
		for _, field := range problem.Fields {
			return &ItemError{Code: field.Code, Message: field.Message}
		}
	}
	return &ItemError{Code: problem.Code, Message: problem.Message}
}

// NotAllowed is the item error of an action that the item's kind does not take.
func NotAllowed(message string) error {
	return &httpx.Error{Status: http.StatusConflict, Code: "not_allowed", Message: message}
}
