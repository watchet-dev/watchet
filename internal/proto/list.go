package proto

import (
	"bytes"
	"encoding/json"
	"errors"
)

// DecodeList decodes a JSON array and stops one element after limit, or at the first element of a wrong type: a few
// bytes of JSON can take a hundred times more memory as a struct. The caller refuses a list longer than limit.
func DecodeList[T any](raw []byte, limit int) ([]T, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start == nil {
		return nil, err
	}
	if start != json.Delim('[') {
		return nil, errors.New("not a list")
	}
	list := []T{}
	for decoder.More() && len(list) <= limit {
		var item T
		if err := decoder.Decode(&item); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, nil
}
