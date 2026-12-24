package proto

import (
	"strings"
	"testing"
)

func TestDecodeListStopsAfterTheLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw  string
		want int
		bad  bool
	}{
		{"[]", 0, false},
		{"null", 0, false},
		{"[1,2,3]", 3, false},
		{"[" + strings.Repeat("1,", 500) + "1]", 4, false},
		{`[1,"a"]`, 0, true},
		{`{"a":1}`, 0, true},
		{"", 0, true},
	} {
		list, err := DecodeList[int]([]byte(tc.raw), 3)
		if len(list) != tc.want || (err != nil) != tc.bad {
			t.Errorf("%.20s: %d items, %v", tc.raw, len(list), err)
		}
	}
}
