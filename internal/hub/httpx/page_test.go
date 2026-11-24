package httpx

import (
	"encoding/base64"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestS0_HTTP_16_S0_STORE_6_KeysetPagination(t *testing.T) {
	items := []int64{2, 4, 6, 8, 10}
	read := func(cursor string) ([]int64, string) {
		t.Helper()
		p, err := ParsePage(httptest.NewRequest("GET", "/?limit=2&cursor="+cursor, nil))
		if err != nil {
			t.Fatal(err)
		}
		var last int64
		if p.HasCursor() {
			if err := p.DecodeCursor(&last); err != nil {
				t.Fatal(err)
			}
		}
		i := slices.IndexFunc(items, func(n int64) bool { return n > last })
		result := slices.Clone(items[i:min(i+p.Limit, len(items))])
		if i+len(result) >= len(items) {
			return result, ""
		}
		next, err := EncodeCursor(result[len(result)-1])
		if err != nil {
			t.Fatal(err)
		}
		return result, next
	}
	first, next := read("")
	items = []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	all := first
	for next != "" {
		var segment []int64
		segment, next = read(next)
		all = append(all, segment...)
	}
	if !slices.Equal(all, []int64{2, 4, 5, 6, 7, 8, 9, 10}) {
		t.Fatalf("pagination: %v", all)
	}
	p, err := ParsePage(httptest.NewRequest("GET", "/", nil))
	if err != nil || p.Limit != 50 || p.HasCursor() {
		t.Fatalf("default page: %+v, %v", p, err)
	}
	for _, q := range []string{
		"?limit=0", "?limit=201", "?limit=invalid", "?limit=", "?limit=2&limit=3",
		"?cursor=!!!", "?cursor=" + base64.RawURLEncoding.EncodeToString([]byte(`{"v":9,"key":[1]}`)),
		"?cursor=" + base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"key":[null]}`)),
		"?cursor=" + base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"key":[1]} {}`)),
	} {
		if _, err := ParsePage(httptest.NewRequest("GET", "/"+q, nil)); err == nil {
			t.Fatalf("invalid page accepted: %s", q)
		}
	}
	cursor, err := EncodeCursor("string", int64(12))
	if err != nil {
		t.Fatal(err)
	}
	p, err = ParsePage(httptest.NewRequest("GET", "/?cursor="+cursor, nil))
	if err != nil {
		t.Fatal(err)
	}
	var name string
	var id int64
	if err := p.DecodeCursor(&id, &name); err == nil {
		t.Fatal("wrong cursor type accepted")
	}
	if err := p.DecodeCursor(&name); err == nil {
		t.Fatal("wrong cursor arity accepted")
	}
	if err := p.DecodeCursor(&name, &id); err != nil || name != "string" || id != 12 {
		t.Fatal("cursor round trip failed")
	}
}

func FuzzCursor(f *testing.F) {
	f.Add("é", int64(-7))
	f.Add("", int64(0))
	f.Fuzz(func(t *testing.T, name string, id int64) {
		name = strings.ToValidUTF8(name, "�")
		cursor, err := EncodeCursor(name, id)
		if err != nil {
			t.Fatal(err)
		}
		p, err := ParsePage(httptest.NewRequest("GET", "/?cursor="+cursor, nil))
		if err != nil {
			t.Fatal(err)
		}
		var gotName string
		var gotID int64
		if err := p.DecodeCursor(&gotName, &gotID); err != nil || gotName != name || gotID != id {
			t.Fatal("cursor round trip failed")
		}
	})
}
