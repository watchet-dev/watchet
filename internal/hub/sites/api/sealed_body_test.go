package api_test

import (
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
)

// siteBody is what the database holds for the only site and what a manager reads.
func siteBody(t *testing.T, h *apptest.Hub, c *apptest.Client, path string) (plain, sealed, shown string) {
	t.Helper()
	row := h.Read(t, "SELECT body, body_sealed FROM sites")[0]
	var got struct{ Body *string }
	r := c.Do("GET", path, nil)
	expect(t, r, 200, "")
	if r.Decode(&got); got.Body != nil {
		shown = *got.Body
	}
	return row["body"].(string), row["body_sealed"].(string), shown
}

func TestS2_API_21_BodyIsStoredSealed(t *testing.T) {
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithFakeNet(true))
	f := h.Seed()
	base := "/api/watchet/w/" + f.W.Slug + "/sites"
	largest := strings.Repeat("a", 65536-len("canary-one")) + "canary-one"
	r := f.Dev.Do("POST", base, map[string]string{"url": "http://localhost/login", "method": "POST", "body": largest})
	expect(t, r, 201, "")
	var site struct{ ID string }
	r.Decode(&site)
	path := base + "/" + site.ID
	check := func(step, want string) string {
		t.Helper()
		plain, sealed, shown := siteBody(t, h, f.Dev, path)
		if plain != "" || (sealed == "") != (want == "") || strings.Contains(sealed, "canary") || shown != want {
			t.Fatalf("%s: plain %.40q, sealed %.40q, shown %.40q", step, plain, sealed, shown)
		}
		return sealed
	}
	check("create", largest)
	expect(t, f.Dev.Do("PATCH", path, map[string]string{"name": "Login"}), 200, "")
	check("another field", largest)
	expect(t, f.Dev.Do("PATCH", path, map[string]string{"body": "canary-two"}), 200, "")
	check("a new body", "canary-two")
	expect(t, f.Dev.Do("PATCH", path, map[string]string{"method": "GET"}), 400, "validation") // the body still counts

	// A site saved before the upgrade is sealed at the next start, and once.
	old := strings.Repeat("canary-old ", 2000) // long enough to leave whole pages behind
	h.Exec(t, "UPDATE sites SET body = ?, body_sealed = ''", old)
	h.Restart()
	first := check("upgrade", old)
	h.Restart() // the stop moves the log into the file
	if h.DatabaseHolds("canary-old") {
		t.Fatal("the old text is still in the database file")
	}
	if second := check("second start", old); second != first {
		t.Fatal("a sealed body was sealed again")
	}
	expect(t, f.Dev.Do("PATCH", path, map[string]string{"method": "GET", "body": ""}), 200, "")
	check("no body", "")
}
