package account_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

type navBody struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

// storedNav is the menu GET /me returns; an absent list fails, the SPA expects both.
func storedNav(t *testing.T, client *apptest.Client) navBody {
	t.Helper()
	var me struct{ User struct{ Nav navBody } }
	response := client.Do("GET", root+"me", nil)
	want(t, response, 200, "")
	response.Decode(&me)
	if me.User.Nav.Order == nil || me.User.Nav.Hidden == nil {
		t.Fatalf("nav has no lists: %+v", me.User.Nav)
	}
	return me.User.Nav
}

func sameNav(a, b navBody) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestS0_NAV_1_MenuIsKeptPerAccount(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	client := h.Login(apptest.AdminEmail, apptest.Password)
	standard := navBody{Order: []string{}, Hidden: []string{}}
	if got := storedNav(t, client); !sameNav(got, standard) {
		t.Fatalf("a new account starts with %+v", got)
	}

	audited := len(h.Read(t, "SELECT id FROM audit_log"))
	menu := navBody{Order: []string{"servers", "overview", "sites"}, Hidden: []string{"sites"}}
	for range 2 { // a repeated request keeps the same menu
		want(t, client.Do("PATCH", root+"account", map[string]any{"nav": menu}), 200, "")
		if got := storedNav(t, client); !sameNav(got, menu) {
			t.Fatalf("stored %+v, want %+v", got, menu)
		}
	}
	if n := len(h.Read(t, "SELECT id FROM audit_log")); n != audited {
		t.Fatalf("arranging the menu wrote %d audit entries", n-audited)
	}
	if got := storedNav(t, h.Login(apptest.AdminEmail, apptest.Password)); !sameNav(got, menu) {
		t.Fatalf("another device sees %+v", got)
	}

	// Another field keeps the menu and is audited as before.
	want(t, client.Do("PATCH", root+"account", map[string]string{"name": "Renamed"}), 200, "")
	if got := storedNav(t, client); !sameNav(got, menu) {
		t.Fatalf("a new name changed the menu to %+v", got)
	}
	if n := len(h.Read(t, "SELECT id FROM audit_log WHERE action = 'account.update'")); n != 1 {
		t.Fatalf("%d account.update entries, want 1", n)
	}

	// An omitted list is empty, so {} is the standard menu.
	want(t, client.Do("PATCH", root+"account", map[string]any{"nav": map[string]any{}}), 200, "")
	if got := storedNav(t, client); !sameNav(got, standard) {
		t.Fatalf("after a reset: %+v", got)
	}
}

func TestS0_NAV_2_MenuValidation(t *testing.T) {
	t.Parallel()
	h := apptest.New(t, apptest.WithAdmin())
	client := h.Login(apptest.AdminEmail, apptest.Password)
	many := make([]string, 51)
	for i := range many {
		many[i] = "s" + strings.Repeat("x", i%30) + string(rune('a'+i/30))
	}
	for name, c := range map[string]struct {
		nav  navBody
		code string
	}{
		"too many sections": {navBody{Order: many}, "too_long"},
		"too many hidden":   {navBody{Hidden: many}, "too_long"},
		"empty id":          {navBody{Order: []string{""}}, "invalid"},
		"long id":           {navBody{Order: []string{strings.Repeat("a", 33)}}, "invalid"},
		"other characters":  {navBody{Hidden: []string{"Sites <b>"}}, "invalid"},
		"repeated id":       {navBody{Order: []string{"sites", "servers", "sites"}}, "invalid"},
	} {
		response := client.Do("PATCH", root+"account", map[string]any{"nav": c.nav})
		want(t, response, 400, "validation")
		var envelope struct {
			Fields map[string]struct{ Code string }
		}
		response.Decode(&envelope)
		if got := envelope.Fields["nav"].Code; got != c.code {
			t.Errorf("%s: nav: %q, want %q", name, got, c.code)
		}
	}
	if got := storedNav(t, client); len(got.Order)+len(got.Hidden) != 0 {
		t.Fatalf("a refused menu was stored: %+v", got)
	}
	// Section ids belong to the SPA, so one the hub never heard of is fine.
	want(t, client.Do("PATCH", root+"account", map[string]any{"nav": navBody{Order: many[:50], Hidden: []string{"some-new_section2"}}}), 200, "")
}
