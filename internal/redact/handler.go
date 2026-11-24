package redact

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
)

type handler struct {
	next     slog.Handler
	bindings []binding
}

type binding struct {
	group string
	attrs []slog.Attr
}

// NewHandler redacts messages and attributes before handing them to next.
func NewHandler(next slog.Handler) slog.Handler { return &handler{next: next} }

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	next := h.next
	clean := slog.NewRecord(r.Time, r.Level, String(r.Message), r.PC)
	for _, b := range h.bindings {
		if b.group != "" {
			if sensitive(b.group) {
				clean.AddAttrs(slog.String(String(b.group), "***"))
				return next.Handle(ctx, clean)
			}
			next = next.WithGroup(String(b.group))
		} else {
			next = next.WithAttrs(cleanAttrs(b.attrs))
		}
	}
	r.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(cleanAttr(a))
		return true
	})
	return next.Handle(ctx, clean)
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return h.with(binding{group: name})
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	return h.with(binding{attrs: attrs})
}

func (h *handler) with(b binding) *handler {
	bindings := make([]binding, len(h.bindings)+1)
	copy(bindings, h.bindings)
	bindings[len(h.bindings)] = b
	return &handler{next: h.next, bindings: bindings}
}

func cleanAttrs(attrs []slog.Attr) []slog.Attr {
	out := make([]slog.Attr, len(attrs))
	for i, attr := range attrs {
		out[i] = cleanAttr(attr)
	}
	return out
}

func cleanAttr(a slog.Attr) slog.Attr {
	key := String(a.Key)
	v := a.Value.Resolve()
	if v.Kind() == slog.KindAny {
		if allowed, ok := v.Any().(Allowed); ok {
			return slog.String(key, allowed.V)
		}
	}
	if sensitive(a.Key) {
		return slog.String(key, "***")
	}
	switch v.Kind() {
	case slog.KindString:
		v = slog.StringValue(String(v.String()))
	case slog.KindGroup:
		v = slog.GroupValue(cleanAttrs(v.Group())...)
	case slog.KindAny:
		v = slog.AnyValue(cleanAny(v.Any()))
	default:
		if shown := v.String(); String(shown) != shown {
			v = slog.StringValue(String(shown))
		}
	}
	return slog.Attr{Key: key, Value: v}
}

func sensitive(key string) bool {
	key = strings.ToLower(key)
	for _, suffix := range []string{"password", "passwd", "secret", "token", "authorization", "cookie", "setup_code", "api_key", "private_key", "encryption_key"} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

func cleanAny(value any) any {
	switch v := value.(type) {
	case *url.URL:
		return URL(v)
	case url.URL:
		return URL(&v)
	case []byte:
		return String(string(v))
	case error, fmt.Stringer:
		return String(fmt.Sprint(v))
	}
	data, err := json.Marshal(value)
	if err != nil {
		return "***"
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return "***"
	}
	return cleanJSON(decoded)
}

func cleanJSON(value any) any {
	switch v := value.(type) {
	case string:
		return String(v)
	case json.Number:
		if clean := String(v.String()); clean != v.String() {
			return clean
		}
	case []any:
		for i, child := range v {
			v[i] = cleanJSON(child)
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			if sensitive(key) {
				out[String(key)] = "***"
			} else {
				out[String(key)] = cleanJSON(child)
			}
		}
		return out
	}
	return value
}
