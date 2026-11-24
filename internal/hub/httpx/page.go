package httpx

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Page holds a list limit and the opaque values for a keyset cursor.
type Page struct {
	Limit int
	key   []json.RawMessage
}

type cursor struct {
	Version int               `json:"v"`
	Key     []json.RawMessage `json:"key"`
}

var cursorEncoding = base64.RawURLEncoding.Strict()

// ParsePage validates list query parameters and the cursor envelope.
func ParsePage(r *http.Request) (Page, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return Page{}, badRequest()
	}
	page := Page{Limit: 50}
	if values, ok := query["limit"]; ok {
		if len(values) != 1 {
			return Page{}, badRequest()
		}
		page.Limit, err = strconv.Atoi(values[0])
		if err != nil || page.Limit < 1 || page.Limit > 200 {
			return Page{}, badRequest()
		}
	}
	values := query["cursor"]
	if len(values) > 1 {
		return Page{}, badRequest()
	}
	if len(values) == 1 && values[0] != "" {
		page.key, err = parseCursor(values[0])
		if err != nil {
			return Page{}, err
		}
	}
	return page, nil
}

func parseCursor(encoded string) ([]json.RawMessage, error) {
	data, err := cursorEncoding.DecodeString(encoded)
	if err != nil || strings.ContainsAny(encoded, "\r\n") || !json.Valid(data) {
		return nil, badRequest()
	}
	var value cursor
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil || value.Version != 1 || len(value.Key) == 0 {
		return nil, badRequest()
	}
	for _, key := range value.Key {
		if !scalar(key) {
			return nil, badRequest()
		}
	}
	return value.Key, nil
}

// HasCursor reports whether the caller supplied a cursor.
func (p Page) HasCursor() bool { return len(p.key) > 0 }

// DecodeCursor validates the number and types of the list's sort keys.
func (p Page) DecodeCursor(dest ...any) error {
	if !p.HasCursor() || len(dest) != len(p.key) {
		return badRequest()
	}
	for i := 0; i < len(p.key) && i < len(dest); i++ {
		if err := json.Unmarshal(p.key[i], dest[i]); err != nil {
			return badRequest()
		}
	}
	return nil
}

// EncodeCursor returns an opaque versioned cursor for the last row's sort keys.
func EncodeCursor(keys ...any) (string, error) {
	if len(keys) == 0 {
		return "", badRequest()
	}
	value := cursor{Version: 1, Key: make([]json.RawMessage, 0, len(keys))}
	for _, key := range keys {
		data, err := json.Marshal(key)
		if err != nil || !scalar(data) {
			return "", badRequest()
		}
		value.Key = append(value.Key, data)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return cursorEncoding.EncodeToString(data), nil
}

func scalar(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	switch data[0] {
	case '"', '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return true
	default:
		return false
	}
}

// WritePage emits a page from a query that requested one extra row.
func WritePage[T any](w http.ResponseWriter, page Page, items []T, key func(T) []any) error {
	var next *string
	if len(items) > page.Limit {
		items = items[:page.Limit]
		cursor, err := EncodeCursor(key(items[len(items)-1])...)
		if err != nil {
			return err
		}
		next = &cursor
	}
	if items == nil {
		items = []T{}
	}
	return JSON(w, http.StatusOK, struct {
		Items []T     `json:"items"`
		Next  *string `json:"next_cursor"`
	}{items, next})
}
