package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

type localeView struct {
	ID   string `json:"id"`
	Lang string `json:"lang"`
	TZ   string `json:"tz"`
}

func TestS9_CH_1_ChannelLanguageAndTimeZone(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	s := h.Seed()
	want(t, s.Dev.Do(http.MethodPatch, "/api/watchet/account", map[string]string{"lang": "ru", "tz": "Europe/Moscow"}), http.StatusOK, "")
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	var ch localeView
	res := s.Dev.Do(http.MethodPost, path, telegramBody("Ops", -1001))
	want(t, res, http.StatusCreated, "")
	res.Decode(&ch)
	if ch.Lang != "ru" || ch.TZ != "Europe/Moscow" {
		t.Fatalf("defaults = %+v", ch)
	}
	body := telegramBody("Night", -1002)
	body["lang"], body["tz"] = "en", "Asia/Tokyo"
	res = s.Dev.Do(http.MethodPost, path, body)
	want(t, res, http.StatusCreated, "")
	var other localeView
	res.Decode(&other)
	if other.Lang != "en" || other.TZ != "Asia/Tokyo" {
		t.Fatalf("chosen = %+v", other)
	}
	for _, bad := range []map[string]any{{"lang": "de"}, {"tz": "Mars/Base"}, {"tz": ""}} {
		res := s.Dev.Do(http.MethodPatch, path+"/"+ch.ID, bad)
		want(t, res, http.StatusBadRequest, "validation")
	}
	body["lang"] = "fr"
	want(t, s.Dev.Do(http.MethodPost, path, body), http.StatusBadRequest, "validation")
	res = s.Dev.Do(http.MethodPatch, path+"/"+ch.ID, map[string]any{"lang": "en", "tz": "UTC"})
	want(t, res, http.StatusOK, "")
	res.Decode(&ch)
	if ch.Lang != "en" || ch.TZ != "UTC" {
		t.Fatalf("patched = %+v", ch)
	}
	audit := h.Read(t, `SELECT meta FROM audit_log WHERE action = 'channel.update'`)
	if len(audit) != 1 || !strings.Contains(audit[0]["meta"].(string), `"fields":["lang","tz"]`) {
		t.Fatalf("update audit = %v", audit)
	}
	stored := h.Read(t, `SELECT lang, tz FROM notification_channels WHERE id = ?`, ch.ID)
	if stored[0]["lang"] != "en" || stored[0]["tz"] != "UTC" {
		t.Fatalf("stored = %v", stored)
	}
}
