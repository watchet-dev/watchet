package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/access"
)

type form struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (f form) Validate() FieldErrors {
	fields := FieldErrors{}
	if f.Name == "" {
		fields["name"] = FieldError{Code: "required", Message: "name is required"}
	}
	if f.Count < 1 {
		fields["count"] = FieldError{Code: "out_of_range", Message: "count is too small"}
	}
	return fields
}

func TestS0_HTTP_4_S0_HTTP_5_S0_HTTP_6_S0_HTTP_7_ValidateBody(t *testing.T) {
	r := fixtureRouter(RouterDeps{})
	r.Handle("POST "+apiPath, access.Public, func(w http.ResponseWriter, r *http.Request) error {
		if r.ContentLength == 0 {
			return noContent(w, r)
		}
		value, err := Decode[form](r)
		if err != nil {
			return err
		}
		return JSON(w, 201, value)
	}, BodyLimit(100))
	for _, tc := range []struct {
		contentType, body string
		length            int64
		want              int
		code, field       string
	}{
		{"application/json; charset=utf-8", `{"name":"ok","count":1}`, -2, 201, "", ""},
		{"text/plain", "plain", -2, 415, "unsupported_media_type", ""},
		{"text/plain", "", -2, 204, "", ""},
		{"text/plain", "", -1, 400, "bad_request", ""},
		{"text/plain", "plain", -1, 415, "unsupported_media_type", ""},
		{"application/json", strings.Repeat(" ", 101), -2, 413, "payload_too_large", ""},
		{"application/json", strings.Repeat(" ", 101), -1, 413, "payload_too_large", ""},
		{"application/json", `{"secret-canary":1}`, -2, 400, "bad_request", ""},
		{"application/json", `{"name":"ok","count":1} {}`, -2, 400, "bad_request", ""},
		{"application/json", `{"name":"bad"`, -2, 400, "bad_request", ""},
		{"application/json", `null`, -2, 400, "bad_request", ""},
		{"application/json", `[]`, -2, 400, "bad_request", ""},
		{"application/json", `{"name":17}`, -2, 400, "validation", "name"},
		{"application/json", `{"name":"ok","count":"secret-canary"}`, -2, 400, "validation", "count"},
		{"application/json", `{}`, -2, 400, "validation", "both"},
	} {
		req := httptest.NewRequest("POST", apiPath, strings.NewReader(tc.body))
		if tc.length != -2 {
			req.ContentLength = tc.length
		}
		req.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want || strings.Contains(w.Body.String(), "secret-canary") {
			t.Fatalf("status=%d, expected %d", w.Code, tc.want)
		}
		if tc.code == "" {
			continue
		}
		var response struct {
			Code   string
			Fields FieldErrors
			ID     string `json:"request_id"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Code != tc.code || response.ID == "" {
			t.Fatalf("error body: %s", w.Body)
		}
		if tc.field == "both" {
			if len(response.Fields) != 2 {
				t.Fatal("validation did not report both fields")
			}
		} else if tc.field != "" && response.Fields[tc.field].Code != "invalid" {
			t.Fatal("wrong JSON type did not identify the field")
		}
	}
}

func FuzzDecode(f *testing.F) {
	f.Add("sample", 0)
	f.Add("sample", 1)
	f.Fuzz(func(t *testing.T, value string, variant int) {
		encoded, _ := json.Marshal(value)
		body := `{"name":"ok","count":1,"extra":` + string(encoded) + `}`
		if variant%2 == 0 {
			body = `{"name":"ok","count":1} ` + string(encoded)
		}
		req := httptest.NewRequest(http.MethodPost, apiPath, strings.NewReader(body))
		defer func() { _ = req.Body.Close() }()
		if _, err := Decode[form](req); err == nil {
			t.Fatal("unknown field or trailing data accepted")
		}
	})
}
