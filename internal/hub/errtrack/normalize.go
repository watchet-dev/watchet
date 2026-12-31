package errtrack

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	shortString   = 200
	maxStoredJSON = 64 << 10
	// contextLines is how many source lines are kept on each side of a frame's line.
	contextLines = 5
)

// Event is the normalized error event stored by the hub.
type Event struct {
	ID              string         `json:"id"`
	IssueID         string         `json:"issue_id,omitempty"`
	TS              int64          `json:"ts_ms"`
	Received        int64          `json:"received_ms"`
	Level           string         `json:"level"`
	Platform        string         `json:"platform"`
	Logger          string         `json:"logger,omitempty"`
	Transaction     string         `json:"transaction,omitempty"`
	Release         string         `json:"release,omitempty"`
	Environment     string         `json:"environment"`
	ServerName      string         `json:"server_name,omitempty"`
	Dist            string         `json:"dist,omitempty"`
	Message         string         `json:"message,omitempty"`
	Title           string         `json:"title"`
	Culprit         string         `json:"culprit,omitempty"`
	Exceptions      []Exception    `json:"exceptions,omitempty"`
	User            *EventUser     `json:"user,omitempty"`
	Request         *EventRequest  `json:"request,omitempty"`
	Tags            [][2]string    `json:"tags,omitempty"`
	Contexts        map[string]any `json:"contexts,omitempty"`
	Breadcrumbs     []Breadcrumb   `json:"breadcrumbs,omitempty"`
	Fingerprint     []string       `json:"fingerprint,omitempty"`
	SDK             *SDK           `json:"sdk,omitempty"`
	Extra           map[string]any `json:"extra,omitempty"`
	messageTemplate string

	sensitiveTags      []int
	sensitiveExtraKeys map[string]bool
}

// Exception is the normalized exception stored by the hub.
type Exception struct {
	Type      string     `json:"type,omitempty"`
	Value     string     `json:"value,omitempty"`
	Module    string     `json:"module,omitempty"`
	Mechanism *Mechanism `json:"mechanism,omitempty"`
	Frames    []Frame    `json:"frames,omitempty"`
}

// Mechanism is the normalized mechanism stored by the hub.
type Mechanism struct {
	Type    string `json:"type,omitempty"`
	Handled *bool  `json:"handled,omitempty"`
}

// Frame is the normalized stack frame stored by the hub.
type Frame struct {
	Filename    string   `json:"filename,omitempty"`
	AbsPath     string   `json:"abs_path,omitempty"`
	Module      string   `json:"module,omitempty"`
	Function    string   `json:"function,omitempty"`
	LineNo      int      `json:"lineno,omitempty"`
	ColNo       int      `json:"colno,omitempty"`
	InApp       bool     `json:"in_app"`
	PreContext  []string `json:"pre_context,omitempty"`
	ContextLine string   `json:"context_line,omitempty"`
	PostContext []string `json:"post_context,omitempty"`
}

// EventUser is the normalized user payload stored by the hub.
type EventUser struct {
	ID       string `json:"id,omitempty"`
	Username string `json:"username,omitempty"`
	Email    string `json:"email,omitempty"`
	IP       string `json:"ip_address,omitempty"`
}

// EventRequest is the normalized request payload stored by the hub.
type EventRequest struct {
	URL     string            `json:"url,omitempty"`
	Method  string            `json:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// Breadcrumb is the normalized breadcrumb stored by the hub.
type Breadcrumb struct {
	Timestamp float64        `json:"timestamp,omitempty"`
	Type      string         `json:"type,omitempty"`
	Category  string         `json:"category,omitempty"`
	Level     string         `json:"level,omitempty"`
	Message   string         `json:"message,omitempty"`
	Data      map[string]any `json:"data,omitempty"`

	sensitiveDataKeys map[string]bool
}

// SDK is the normalized SDK identity stored by the hub.
type SDK struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type rawObject map[string]json.RawMessage

func object(raw json.RawMessage) rawObject {
	var value rawObject
	_ = json.Unmarshal(raw, &value)
	return value
}

func array(raw json.RawMessage) []json.RawMessage {
	var value []json.RawMessage
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return value
}

func rawString(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func (r rawObject) str(key string) string { return cutBytes(rawString(r[key]), shortString) }
func (r rawObject) int(key string) int {
	var value int
	if json.Unmarshal(r[key], &value) != nil {
		return 0
	}
	return value
}

func normalize(payload []byte, fallbackID string, received time.Time, keepExtra bool) Event {
	root := object(payload)
	e := Event{
		ID: firstString(normalizeID(rawString(root["event_id"])), fallbackID), TS: eventTimestamp(root["timestamp"], received), Received: received.UnixMilli(),
		Level: root.str("level"), Platform: root.str("platform"), Logger: root.str("logger"),
		Transaction: root.str("transaction"), Release: root.str("release"), Environment: root.str("environment"),
		ServerName: root.str("server_name"), Dist: root.str("dist"),
		Exceptions: normalizeExceptions(root["exception"]),
		Contexts:   normalizeContexts(root["contexts"]), Breadcrumbs: normalizeBreadcrumbs(root["breadcrumbs"]),
		Fingerprint: normalizeFingerprint(root["fingerprint"]),
	}
	e.Tags, e.sensitiveTags = normalizeTags(root["tags"])
	if e.ID == "" {
		e.ID = newEventID()
	}
	if levelRank(e.Level) == 0 {
		e.Level = "error"
	}
	if !slices.Contains([]string{"php", "javascript", "node", "python", "go", "other"}, e.Platform) {
		e.Platform = "other"
	}
	if e.Environment == "" {
		e.Environment = "production"
	}
	e.Message, e.messageTemplate = normalizeMessage(root)
	if r := object(root["user"]); r != nil {
		e.User = &EventUser{userID(r["id"]), r.str("username"), r.str("email"), r.str("ip_address")}
	}
	if r := object(root["request"]); r != nil {
		e.Request = normalizeRequest(r)
	}
	if sdk := object(root["sdk"]); sdk != nil {
		e.SDK = &SDK{sdk.str("name"), sdk.str("version")}
	}
	if keepExtra {
		e.Extra, e.sensitiveExtraKeys = boundedObject(root["extra"], 4<<10, shortString)
	}
	return e
}

func levelRank(level string) int {
	switch level {
	case "fatal":
		return 5
	case "error":
		return 4
	case "warning":
		return 3
	case "info":
		return 2
	case "debug":
		return 1
	default:
		return 0
	}
}

func cutBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

func eventTimestamp(raw json.RawMessage, received time.Time) int64 {
	var parsed time.Time
	if text := rawString(raw); text != "" {
		parsed, _ = time.Parse(time.RFC3339, text)
	} else if f, err := strconv.ParseFloat(string(raw), 64); err == nil {
		low := received.Add(-30 * 24 * time.Hour)
		high := received.Add(time.Minute)
		if millis := f * 1000; millis >= float64(low.UnixMilli()) && millis <= float64(high.UnixMilli()) {
			return int64(millis)
		}
	}
	if parsed.IsZero() || parsed.Before(received.Add(-30*24*time.Hour)) || parsed.After(received.Add(time.Minute)) {
		return received.UnixMilli()
	}
	return parsed.UnixMilli()
}

func normalizeExceptions(raw json.RawMessage) []Exception {
	list := array(raw)
	if wrapper := object(raw); wrapper != nil {
		values, ok := wrapper["values"]
		if ok {
			list = array(values)
		} else {
			list = []json.RawMessage{raw}
		}
	}
	if len(list) > 5 {
		list = list[len(list)-5:]
	}
	exceptions := make([]Exception, 0, len(list))
	for _, entry := range list {
		r := object(entry)
		if r == nil {
			continue
		}
		e := Exception{Type: r.str("type"), Value: cutBytes(rawString(r["value"]), 1024), Module: r.str("module")}
		if m := object(r["mechanism"]); m != nil {
			e.Mechanism = &Mechanism{Type: m.str("type")}
			e.Mechanism.Handled = boolean(m["handled"])
		}
		e.Frames = normalizeFrames(object(r["stacktrace"])["frames"])
		exceptions = append(exceptions, e)
	}
	return exceptions
}

// boolean reads a JSON boolean; a value of any other type is absent (S4-NRM-2).
func boolean(raw json.RawMessage) *bool {
	var v bool
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		v = true
	case "false":
	default:
		return nil
	}
	return &v
}

func normalizeFrames(raw json.RawMessage) []Frame {
	list := array(raw)
	if len(list) > 50 {
		list = append(list[:10], list[len(list)-40:]...)
	}
	frames := make([]Frame, 0, len(list))
	for _, entry := range list {
		r := object(entry)
		if r == nil {
			continue
		}
		f := Frame{
			Filename: cutBytes(rawString(r["filename"]), 500), AbsPath: cutBytes(rawString(r["abs_path"]), 500),
			Module: r.str("module"), Function: r.str("function"), LineNo: r.int("lineno"), ColNo: r.int("colno"),
			ContextLine: r.str("context_line"),
			PreContext:  normalizeLines(lastItems(r["pre_context"], contextLines)), PostContext: normalizeLines(array(r["post_context"])),
		}
		_ = json.Unmarshal(r["in_app"], &f.InApp)
		frames = append(frames, f)
	}
	return frames
}

// lastItems returns the last n entries of an array: the lines before a failing one are nearest at the end.
func lastItems(raw json.RawMessage, n int) []json.RawMessage {
	list := array(raw)
	return list[max(0, len(list)-n):]
}

func normalizeLines(list []json.RawMessage) []string {
	list = list[:min(contextLines, len(list))]
	lines := make([]string, 0, len(list))
	for _, entry := range list {
		var text string
		if json.Unmarshal(entry, &text) == nil {
			lines = append(lines, cutBytes(text, shortString))
		}
	}
	return lines
}

func normalizeMessage(root rawObject) (message, template string) {
	log := object(root["logentry"])
	template = rawString(log["message"])
	message = firstString(rawString(log["formatted"]), template, rawString(root["message"]))
	if message == "" {
		m := object(root["message"])
		message = firstString(rawString(m["formatted"]), rawString(m["message"]))
	}
	return cutBytes(message, 8<<10), cutBytes(firstString(template, message), 8<<10)
}

func firstString(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// userID reads a string or a number, whose digits are kept as sent: apps often send an integer key.
func userID(raw json.RawMessage) string {
	if len(raw) > 0 && (raw[0] == '-' || isDigit(raw[0])) {
		return cutBytes(string(raw), shortString)
	}
	return cutBytes(rawString(raw), shortString)
}

func normalizeRequest(r rawObject) *EventRequest {
	request := &EventRequest{URL: cutBytes(rawString(r["url"]), 2000), Method: r.str("method")}
	for key, raw := range object(r["headers"]) {
		key = http.CanonicalHeaderKey(key)
		if key != "User-Agent" && key != "Referer" && key != "Content-Type" {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) == nil {
			if request.Headers == nil {
				request.Headers = make(map[string]string, 3)
			}
			request.Headers[key] = cutBytes(value, shortString)
		}
	}
	return request
}

func normalizeTags(raw json.RawMessage) ([][2]string, []int) {
	var tags [][2]string
	var sensitiveTags []int
	add := func(key string, raw json.RawMessage) {
		sensitive := len(key) > 32 && sensitiveKey.MatchString(key)
		if sensitive {
			sensitiveTags = append(sensitiveTags, len(tags))
		}
		tags = append(tags, [2]string{cutBytes(key, 32), cutBytes(tagValue(raw), shortString)})
	}
	if len(raw) > 0 && raw[0] == '{' {
		eachObjectEntry(raw, func(key string, raw json.RawMessage) bool {
			add(key, raw)
			return len(tags) < 50
		})
		return tags, sensitiveTags
	}
	for _, entry := range array(raw) {
		pair := array(entry)
		if len(pair) != 2 {
			continue
		}
		var key string
		if len(pair[0]) == 0 || pair[0][0] != '"' || json.Unmarshal(pair[0], &key) != nil {
			continue
		}
		add(key, pair[1])
		if len(tags) == 50 {
			break
		}
	}
	return tags, sensitiveTags
}

func tagValue(raw json.RawMessage) string {
	if len(raw) > 0 && raw[0] == '"' {
		return rawString(raw)
	}
	var value bytes.Buffer
	if json.Compact(&value, raw) != nil {
		return ""
	}
	return strings.ToValidUTF8(value.String(), "�")
}

func normalizeFingerprint(raw json.RawMessage) []string {
	list := array(raw)
	out := make([]string, 0, min(10, len(list)))
	for _, entry := range list[:min(10, len(list))] {
		out = append(out, cutBytes(tagValue(entry), shortString))
	}
	return out
}

func normalizeContexts(raw json.RawMessage) map[string]any {
	all := object(raw)
	contexts := make(map[string]any, len(all))
	for _, k := range []string{"os", "runtime", "browser", "device", "app"} {
		r := object(all[k])
		var a, b, keyA, keyB string
		switch k {
		case "device":
			keyA, keyB = "family", "model"
			a, b = r.str(keyA), r.str(keyB)
		case "app":
			keyA, keyB = "name", "version"
			a, b = r.str("app_name"), r.str("app_version")
		default:
			keyA, keyB = "name", "version"
			a, b = r.str(keyA), r.str(keyB)
		}
		fields := make(map[string]any, 2)
		if a != "" {
			fields[keyA] = a
		}
		if b != "" {
			fields[keyB] = b
		}
		if len(fields) > 0 {
			contexts[k] = fields
		}
	}
	if trace := object(all["trace"]).str("trace_id"); trace != "" {
		contexts["trace_id"] = trace
	}
	return contexts
}

func normalizeBreadcrumbs(raw json.RawMessage) []Breadcrumb {
	if wrapper := object(raw); wrapper != nil {
		raw = wrapper["values"]
	}
	list := array(raw)
	if len(list) > 30 {
		list = list[len(list)-30:]
	}
	result := make([]Breadcrumb, 0, len(list))
	for _, entry := range list {
		r := object(entry)
		if r == nil {
			continue
		}
		b := Breadcrumb{
			Type: r.str("type"), Category: r.str("category"), Level: r.str("level"),
			Message: cutBytes(rawString(r["message"]), 500),
		}
		b.Data, b.sensitiveDataKeys = boundedObject(r["data"], 1024, 500)
		if err := json.Unmarshal(r["timestamp"], &b.Timestamp); err != nil {
			if parsed, err := time.Parse(time.RFC3339, rawString(r["timestamp"])); err == nil {
				b.Timestamp = float64(parsed.UnixMilli()) / 1000
			}
		}
		result = append(result, b)
	}
	return result
}

func eachObjectEntry(raw json.RawMessage, visit func(string, json.RawMessage) bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if delim, err := dec.Token(); err != nil || delim != json.Delim('{') {
		return
	}
	for dec.More() {
		key, err := dec.Token()
		var value json.RawMessage
		if err != nil || dec.Decode(&value) != nil {
			return
		}
		if !visit(key.(string), value) {
			return
		}
	}
}

// boundedObject keeps the entries of a JSON object while its encoding fits maxSize. The encoded size is
// tracked per entry, so a payload of many repeated keys costs work linear in its length.
func boundedObject(raw json.RawMessage, maxSize, stringSize int) (map[string]any, map[string]bool) {
	values := make(map[string]any)
	entrySizes := make(map[string]int)
	size := len("{}")
	var sensitiveKeys map[string]bool
	eachObjectEntry(raw, func(k string, raw json.RawMessage) bool {
		// A nested value takes many times its own size once decoded, so one that cannot fit is not decoded at all.
		// The allowance leaves room for long strings inside it, which are cut below.
		if raw[0] != '"' && len(raw) > 16*maxSize {
			return false
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var value any
		if dec.Decode(&value) != nil {
			return true
		}
		sensitive := len(k) > shortString && sensitiveKey.MatchString(k)
		key := cutBytes(k, shortString)
		value = mapStrings(value, func(s string) string { return cutBytes(s, stringSize) }, false)
		entry, err := json.Marshal(map[string]any{key: value})
		if err != nil {
			return false
		}
		entrySize := len(entry) - len("{}")
		next := size + entrySize
		if old, exists := entrySizes[key]; exists {
			next -= old
		} else if len(values) > 0 {
			next += len(",")
		}
		if next > maxSize {
			return false
		}
		size, values[key], entrySizes[key] = next, value, entrySize
		if sensitive {
			if sensitiveKeys == nil {
				sensitiveKeys = make(map[string]bool)
			}
			sensitiveKeys[key] = true
		} else {
			delete(sensitiveKeys, key)
		}
		return true
	})
	if len(values) == 0 {
		return nil, nil
	}
	return values, sensitiveKeys
}

func objectSize(value map[string]any) int {
	encoded, err := json.Marshal(value)
	if err != nil {
		return 1 << 30
	}
	return len(encoded)
}

func deriveLabels(e *Event) {
	e.Culprit = cutBytes(e.Transaction, shortString)
	if len(e.Exceptions) == 0 {
		e.Title = cutBytes(firstString(firstLine(e.Message), "<unlabeled event>"), shortString)
		return
	}
	outer := e.Exceptions[len(e.Exceptions)-1]
	e.Title = firstString(outer.Type, "Error")
	if value := firstLine(outer.Value); value != "" {
		e.Title += ": " + value
	}
	e.Title = cutBytes(e.Title, shortString)
	for i := len(outer.Frames) - 1; i >= 0; i-- {
		f := outer.Frames[i]
		if !f.InApp {
			continue
		}
		file := firstString(f.Module, f.Filename)
		switch {
		case file == "":
			e.Culprit = f.Function
		case f.Function == "":
			e.Culprit = file
		default:
			e.Culprit = file + " in " + f.Function
		}
		e.Culprit = cutBytes(e.Culprit, shortString)
		break
	}
}

func firstLine(s string) string {
	head, _, _ := strings.Cut(s, "\n")
	return strings.TrimSuffix(head, "\r")
}

// storedJSON encodes an event within maxStoredJSON. Each trimming step gets the number of bytes over the limit,
// encodes only the parts it removes and reports whether the event may fit now, so an event with many parts is
// encoded whole a fixed number of times (S4-NRM-8).
func storedJSON(e Event) ([]byte, error) {
	raw, err := json.Marshal(e)
	if err != nil || len(raw) <= maxStoredJSON {
		return raw, err
	}
	// Preserve the full normalized event for grouping and a possible privacy recheck.
	e.Exceptions = slices.Clone(e.Exceptions)
	for i := range e.Exceptions {
		e.Exceptions[i].Frames = slices.Clone(e.Exceptions[i].Frames)
	}
	for _, trim := range []func(e *Event, excess int) (bool, error){
		trimBreadcrumbs, dropFrameContext, dropExtra, trimFrames, trimMessage, dropTags,
	} {
		mayFit, err := trim(&e, len(raw)-maxStoredJSON)
		if err != nil {
			return nil, err
		}
		if !mayFit {
			continue
		}
		if raw, err = json.Marshal(e); err != nil || len(raw) <= maxStoredJSON {
			return raw, err
		}
	}
	for i := range e.Exceptions {
		ex := &e.Exceptions[i]
		ex.Value = cutBytes(ex.Value, shortString)
		ex.Module, ex.Frames = "", nil
	}
	e.User, e.Request, e.Contexts = nil, nil, nil
	e.Fingerprint, e.SDK = nil, nil
	return json.Marshal(e)
}

// trimBreadcrumbs removes the oldest breadcrumbs until excess bytes are gone.
func trimBreadcrumbs(e *Event, excess int) (bool, error) {
	for excess > 0 && len(e.Breadcrumbs) > 0 {
		size, err := elementSize(e.Breadcrumbs[0])
		if err != nil {
			return false, err
		}
		excess -= size
		e.Breadcrumbs = e.Breadcrumbs[1:]
	}
	// The last breadcrumb takes the field itself with it.
	return excess <= len(`"breadcrumbs":[],`), nil
}

func dropFrameContext(e *Event, _ int) (bool, error) {
	for i := range e.Exceptions {
		for j := range e.Exceptions[i].Frames {
			f := &e.Exceptions[i].Frames[j]
			f.PreContext, f.PostContext, f.ContextLine = nil, nil, ""
		}
	}
	return true, nil
}

func dropExtra(e *Event, _ int) (bool, error) {
	had := e.Extra != nil
	e.Extra = nil
	return had, nil
}

// trimFrames removes frames from the middle of the longest stack until excess bytes are gone, down to ten per stack.
func trimFrames(e *Event, excess int) (bool, error) {
	for excess > 0 {
		longest := -1
		for i, ex := range e.Exceptions {
			if len(ex.Frames) > 10 && (longest < 0 || len(ex.Frames) > len(e.Exceptions[longest].Frames)) {
				longest = i
			}
		}
		if longest < 0 {
			break
		}
		frames := e.Exceptions[longest].Frames
		middle := 3 + (len(frames)-10)/2
		size, err := elementSize(frames[middle])
		if err != nil {
			return false, err
		}
		excess -= size
		e.Exceptions[longest].Frames = slices.Delete(frames, middle, middle+1)
	}
	return true, nil
}

func trimMessage(e *Event, _ int) (bool, error) {
	e.Message = cutBytes(e.Message, 1024)
	return true, nil
}

func dropTags(e *Event, _ int) (bool, error) {
	e.Tags = nil
	return true, nil
}

// elementSize is what an array element takes in its encoded array, its comma included.
func elementSize(value any) (int, error) {
	raw, err := json.Marshal(value)
	return len(raw) + len(","), err
}

func encodeEvent(e Event) ([]byte, error) {
	raw, err := storedJSON(e)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(raw); err != nil {
		_ = w.Close()
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeStored(data []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var raw bytes.Buffer
	n, err := io.CopyN(&raw, r, maxStoredJSON+1)
	if n > maxStoredJSON {
		return nil, errors.New("stored event exceeds the body limit")
	}
	if !errors.Is(err, io.EOF) && err != nil {
		return nil, err
	}
	return raw.Bytes(), nil
}

func mapStrings(value any, filter func(string) string, filterKeys bool) any {
	switch v := value.(type) {
	case string:
		return filter(v)
	case map[string]any:
		for key, value := range v {
			if filterKeys && sensitiveKey.MatchString(key) {
				v[key] = filtered
				continue
			}
			v[key] = mapStrings(value, filter, filterKeys)
		}
	case []any:
		for i, item := range v {
			v[i] = mapStrings(item, filter, filterKeys)
		}
	}
	return value
}
