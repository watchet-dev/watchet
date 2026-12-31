package api_test

import (
	"net/http"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

func TestS3_API_1_S3_API_2_S3_API_3_S3_API_4_S3_API_7_S3_API_8_S3_API_9_S3_CFG_3_ReadRoutes(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin())
	f := h.Seed()
	base := "/api/watchet/w/" + f.W.Slug + "/servers"
	if r := f.Obs.Do(http.MethodGet, base+"/live", nil); r.Status() != 200 || string(r.Body()) != `{"servers":{}}`+"\n" {
		t.Fatal(r.Status(), r.Body())
	}
	r := f.Dev.Do(http.MethodPost, base, map[string]any{"name": "Read fixture"})
	if r.Status() != 201 {
		t.Fatal(r.Status(), r.Body())
	}
	var issue struct {
		Server struct {
			ID      string
			Offline int `json:"offline_after_s"`
		}
	}
	r.Decode(&issue)
	id := issue.Server.ID
	if issue.Server.Offline != 90 {
		t.Fatal(issue)
	}
	other := "/api/watchet/w/" + f.W2.Slug + "/servers"
	for _, path := range []string{other + "/" + id + "/latest", other + "/" + id + "/metrics", other + "/" + id + "/metrics/disks", other + "/" + id + "/metrics/temperatures", other + "/" + id + "/metrics/fans", other + "/" + id + "/metrics/containers?name=web", other + "/sparklines?ids=" + id} {
		if r := f.Other.Do(http.MethodGet, path, nil); r.Status() != 404 {
			t.Fatal(path, r.Status(), r.Body())
		}
	}
	for _, path := range []string{base + "/" + id + "/metrics?fields=unknown", base + "/" + id + "/metrics?res=bad", base + "/" + id + "/metrics/disks?res=raw", base + "/" + id + "/metrics/temperatures?res=raw", base + "/" + id + "/metrics/fans?res=raw", base + "/" + id + "/metrics/containers", base + "/" + id + "/metrics/containers?name=web&res=raw", base + "/sparklines?ids=" + id + "&minutes=9"} {
		if r := f.Obs.Do(http.MethodGet, path, nil); r.Status() != 400 {
			t.Fatal(path, r.Status(), r.Body())
		}
	}
	for _, path := range []string{base + "/live", base + "/" + id + "/latest", base + "/" + id + "/metrics", base + "/" + id + "/metrics/disks", base + "/" + id + "/metrics/temperatures", base + "/" + id + "/metrics/fans", base + "/" + id + "/metrics/containers?name=web", base + "/sparklines?ids=" + id} {
		if r := f.Obs.Do(http.MethodGet, path, nil); r.Status() != 200 {
			t.Fatal(path, r.Status(), r.Body())
		}
	}
	if r := f.Dev.Do(http.MethodPatch, base+"/"+id, map[string]int{"send_interval_s": 80}); r.Status() != 200 {
		t.Fatal(r.Status(), r.Body())
	} else {
		var server struct {
			Offline int `json:"offline_after_s"`
		}
		r.Decode(&server)
		if server.Offline != 240 {
			t.Fatal(server)
		}
	}
	if r := f.Dev.Do(http.MethodDelete, base+"/"+id, nil, apptest.Confirm("server.delete", id)); r.Status() != 204 {
		t.Fatal(r.Status(), r.Body())
	}
	if r := f.Obs.Do(http.MethodGet, base+"/"+id+"/latest", nil); r.Status() != 404 || r.Code() != "not_found" {
		t.Fatal(r.Status(), r.Body())
	}
}
