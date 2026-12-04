package sites

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/textproto"
	"strings"
)

var errHeaders = errors.New("invalid check headers")

func parseHeaders(raw []byte, old map[string]string) (map[string]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if t, err := decoder.Token(); err != nil || t != json.Delim('{') {
		return nil, errHeaders
	}
	headers := make(map[string]string)
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return nil, errHeaders
		}
		key, ok := name.(string)
		if !ok || !validHeaderName(key) || len(headers) >= 20 {
			return nil, errHeaders
		}
		key = textproto.CanonicalMIMEHeaderKey(key)
		if _, exists := headers[key]; exists {
			return nil, errHeaders
		}
		var value *string
		if err := decoder.Decode(&value); err != nil || value == nil || len(*value) > 2048 || strings.ContainsAny(*value, "\r\n\x00") {
			return nil, errHeaders
		}
		if *value == headerMask {
			previous, exists := old[key]
			if !exists {
				return nil, errHeaders
			}
			headers[key] = previous
		} else {
			headers[key] = *value
		}
	}
	encoded, err := json.Marshal(headers)
	if err != nil || len(encoded) > 8<<10 {
		return nil, errHeaders
	}
	return headers, nil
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
	if strings.HasPrefix(name, "proxy-") {
		return false
	}
	for _, c := range name {
		token := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^`_|~", c)
		if !token {
			return false
		}
	}
	return true
}
