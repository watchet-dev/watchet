package servers

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/groups"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

type FieldSet struct {
	Name     string
	Columns  []string
	Writable []string
	Validate func(column string, raw json.RawMessage) (any, error)
	Derived  func(row map[string]any) map[string]any
}

var (
	fieldName      = regexp.MustCompile(`^[a-z][a-z0-9_]{1,62}$`)
	tagName        = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,31}$`)
	reservedFields = strings.Fields("id workspace_id name tags update_available update_cmd muted_until_ms group_id token_hash token_prefix token_shared token_gen enroll_code_hash enroll_expires_ms enrolled_ms connected session_id connected_ms last_seen_ms agent_version release_version host_info capabilities created updated outdated enrolled enroll_pending")
)

func (s *Service) RegisterFields(f FieldSet) error {
	if s.frozen || f.Name == "" || len(f.Columns) == 0 || len(f.Writable) > 0 && f.Validate == nil {
		return errors.New("invalid server field set")
	}
	for _, existing := range s.fields {
		if existing.Name == f.Name {
			return errors.New("duplicate server field set")
		}
	}
	seen := make(map[string]bool, len(f.Columns))
	for _, column := range f.Columns {
		if !fieldName.MatchString(column) || slices.Contains(reservedFields, column) || slices.Contains(s.columns, column) || seen[column] {
			return errors.New("invalid or duplicate server field")
		}
		seen[column] = true
	}
	for _, column := range f.Writable {
		if !seen[column] {
			return errors.New("writable server field is outside its field set")
		}
	}
	s.columns = append(s.columns, f.Columns...)
	s.fields = append(s.fields, FieldSet{Name: f.Name, Derived: f.Derived})
	for _, column := range f.Writable {
		s.writable[column] = f.Validate
	}
	return nil
}

// BodyFields are the names Patch takes (S26-DOC-1), those of other packages once they are registered.
func (s *Service) BodyFields() []string {
	fields := slices.AppendSeq([]string{"group_id", "muted_until_ms", "name", "tags"}, maps.Keys(s.writable))
	slices.Sort(fields)
	return fields
}

func (s *Service) Patch(ctx context.Context, tx *db.Tx, ws, id, actor string, fields map[string]json.RawMessage) (Server, error) {
	keys := slices.Sorted(maps.Keys(fields))
	if len(keys) == 0 {
		return s.Get(ctx, tx, ws, id)
	}
	values := make([]any, 0, len(keys))
	var validation *httpx.Error
	for _, key := range keys {
		var value any
		var err error
		if key == "group_id" {
			value, _, err = groups.Take(ctx, tx, ws, fields)
		} else {
			value, err = s.validateField(key, fields[key], tx.Now())
		}
		if err != nil {
			var problem *httpx.Error
			if !errors.As(err, &problem) || problem.Code != "validation" || len(problem.Fields) == 0 {
				return Server{}, err
			}
			if validation == nil {
				details := *problem
				details.Fields = maps.Clone(problem.Fields)
				validation = &details
			} else {
				maps.Copy(validation.Fields, problem.Fields)
			}
		}
		values = append(values, value)
	}
	if validation != nil {
		return Server{}, validation
	}
	if err := updateFields(ctx, tx, ws, id, keys, values); err != nil {
		return Server{}, err
	}
	meta := struct {
		Fields []string `json:"fields"`
	}{keys}
	if err := auditServer(ctx, tx, ws, id, actor, "server.update", meta); err != nil {
		return Server{}, err
	}
	if s.pushConfig != nil {
		tx.AfterCommit(func() { _ = s.pushConfig(context.WithoutCancel(ctx), id) })
	}
	return s.Get(ctx, tx, ws, id)
}

func (s *Service) validateField(key string, raw json.RawMessage, now time.Time) (any, error) {
	switch key {
	case "name":
		var name string
		if json.Unmarshal(raw, &name) != nil || !validName(name) {
			return nil, badFields()
		}
		return name, nil
	case "tags":
		var tags []string
		if json.Unmarshal(raw, &tags) != nil || tags == nil || !validTags(tags) {
			return nil, badFields()
		}
		return encodeTags(tags)
	case "muted_until_ms":
		var stamp *int64
		if json.Unmarshal(raw, &stamp) != nil || stamp != nil && (*stamp < now.AddDate(-1, 0, 0).UnixMilli() || *stamp > now.AddDate(1, 0, 0).UnixMilli()) {
			return nil, badFields()
		}
		return stamp, nil
	default:
		validate := s.writable[key]
		if validate == nil {
			return nil, badFields()
		}
		value, err := validate(key, raw)
		if err != nil {
			var problem *httpx.Error
			if errors.As(err, &problem) && problem.Code == "validation" && len(problem.Fields) != 0 {
				return nil, problem
			}
			return nil, badFields()
		}
		return value, nil
	}
}

func (s *Service) applyDerived(item *Server) {
	for _, fields := range s.fields {
		if fields.Derived != nil {
			maps.Copy(item.Fields, fields.Derived(item.Fields))
		}
	}
}

func validName(name string) bool {
	return utf8.ValidString(name) && len(name) > 0 && utf8.RuneCountInString(name) <= 80
}

func validTags(tags []string) bool {
	if len(tags) > 10 {
		return false
	}
	seen := make(map[string]bool, len(tags))
	for _, tag := range tags {
		if seen[tag] || !tagName.MatchString(tag) {
			return false
		}
		seen[tag] = true
	}
	return true
}

func encodeTags(tags []string) (string, error) {
	if tags == nil {
		return "[]", nil
	}
	raw, err := json.Marshal(tags)
	return string(raw), err
}

func badFields() error {
	return &httpx.Error{Status: 400, Code: "bad_request", Message: "Invalid server fields"}
}

func (s Server) MarshalJSON() ([]byte, error) {
	type plain Server
	raw, err := json.Marshal(plain(s))
	if err != nil || len(s.Fields) == 0 {
		return raw, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	for key, value := range s.Fields {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		fields[key] = encoded
	}
	return json.Marshal(fields)
}

var numericVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// describeVersion is a release as the build stamps it from `git describe`: the tag's MAJOR.MINOR.PATCH, then
// "-N-g<hash>" for N commits after it.
var describeVersion = regexp.MustCompile(`^([0-9]{1,9})\.([0-9]{1,9})\.([0-9]{1,9})(?:-([0-9]{1,9})-g[0-9a-f]+)?$`)

// updateAvailable reports whether an agent runs a build older than the hub's agent release (S1-SRV-12). A hub
// without one offers no update; an agent version that does not parse (dev, main) predates releases, so it is older.
// Commits after the release's tag do not make an agent older.
func updateAvailable(agent, agentRelease string) bool {
	h := describeVersion.FindStringSubmatch(agentRelease)
	if h == nil || agent == "" {
		return false
	}
	a := describeVersion.FindStringSubmatch(agent)
	if a == nil {
		return true
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(h[i])
		if x != y {
			return x < y
		}
	}
	return false
}

func outdated(version, minimum string) bool {
	core, _, _ := strings.Cut(version, "+")
	core, _, _ = strings.Cut(core, "-")
	if !numericVersion.MatchString(core) || !numericVersion.MatchString(minimum) {
		return false
	}
	a, b := strings.Split(core, "."), strings.Split(minimum, ".")
	for i := range a {
		x, y := strings.TrimLeft(a[i], "0"), strings.TrimLeft(b[i], "0")
		if len(x) != len(y) {
			return len(x) < len(y)
		}
		if x != y {
			return x < y
		}
	}
	return false
}
