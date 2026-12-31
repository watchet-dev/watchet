package sites

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/textproto"
	"strings"
)

var errHeaders = errors.New("invalid check headers")

// parseHeaders also reports whether any value was taken from the stored set.
func parseHeaders(raw []byte, old map[string]string) (map[string]string, bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if t, err := decoder.Token(); err != nil || t != json.Delim('{') {
		return nil, false, errHeaders
	}
	headers := make(map[string]string)
	reused := false
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return nil, false, errHeaders
		}
		key, ok := name.(string)
		if !ok || !validHeaderName(key) || len(headers) >= 20 {
			return nil, false, errHeaders
		}
		key = textproto.CanonicalMIMEHeaderKey(key)
		if _, exists := headers[key]; exists {
			return nil, false, errHeaders
		}
		var value *string
		if err := decoder.Decode(&value); err != nil || value == nil || len(*value) > 2048 || strings.ContainsAny(*value, "\r\n\x00") {
			return nil, false, errHeaders
		}
		if *value == headerMask {
			previous, exists := old[key]
			if !exists {
				return nil, false, errHeaders
			}
			headers[key] = previous
			reused = true
		} else {
			headers[key] = *value
		}
	}
	encoded, err := json.Marshal(headers)
	if err != nil || len(encoded) > 8<<10 {
		return nil, false, errHeaders
	}
	return headers, reused, nil
}

func validHeaderName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	name = strings.ToLower(name)
	switch name {
	case "host", "content-length", "transfer-encoding", "connection", "upgrade", "te", "trailer", "keep-alive":
		return false
	}
	return !strings.HasPrefix(name, "proxy-") && headerName(name)
}

// headerName reports whether name can be the name of a header.
func headerName(name string) bool {
	for _, c := range strings.ToLower(name) {
		token := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^`_|~", c)
		if !token {
			return false
		}
	}
	return true
}
