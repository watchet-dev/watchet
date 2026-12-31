package email_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/apptest"
	"github.com/watchet-dev/watchet/internal/hub/notify/email"
)

const (
	smtpPassword = "smtp-secret-password"
	smtpPath     = "/api/watchet/hub/smtp"
)

func want(t *testing.T, res *apptest.Response, status int, code string) {
	t.Helper()
	if res.Status() != status || code != "" && res.Code() != code {
		t.Fatalf("got %d %s, want %d %s: %s", res.Status(), res.Code(), status, code, res.Body())
	}
}

func smtpHub(t *testing.T) (*apptest.Hub, apptest.Seed, *email.FakeSMTP) {
	t.Helper()
	f := email.NewFakeSMTP(t, "starttls", "PLAIN", "LOGIN")
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithSMTP(f.Network))
	return h, h.Seed(), f
}

// saveSMTP saves the settings with the password confirmation a save needs (S15-SMTP-4).
func saveSMTP(c *apptest.Client, body any) *apptest.Response {
	return c.Do(http.MethodPut, smtpPath, body, apptest.Confirm("smtp.update", "global"))
}

func smtpBody(limit int) map[string]any {
	return map[string]any{
		"host": email.FakeHost, "port": 587, "security": "starttls", "user": "watchet", "password": smtpPassword,
		"from": "alerts@example.com", "daily_limit": limit,
	}
}

type settingsView struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Security   string `json:"security"`
	User       string `json:"user"`
	Password   string `json:"password"`
	From       string `json:"from"`
	DailyLimit int    `json:"daily_limit"`
	Sent24h    int64  `json:"sent_24h"`
}

func settingsOf(t *testing.T, c *apptest.Client) settingsView {
	t.Helper()
	res := c.Do(http.MethodGet, smtpPath, nil)
	want(t, res, http.StatusOK, "")
	if res.Contains(smtpPassword) {
		t.Fatalf("the password left the hub: %s", res.Body())
	}
	var v settingsView
	res.Decode(&v)
	return v
}

type testResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

type channel struct {
	ID     string         `json:"id"`
	Config map[string]any `json:"config"`
}

func createEmail(t *testing.T, c *apptest.Client, path string, to ...string) channel {
	t.Helper()
	res := c.Do(http.MethodPost, path, map[string]any{"name": "Mail", "type": "email", "config": map[string]any{"to": to}})
	want(t, res, http.StatusCreated, "")
	var ch channel
	res.Decode(&ch)
	return ch
}

func testSend(t *testing.T, c *apptest.Client, path string) testResult {
	t.Helper()
	res := c.Do(http.MethodPost, path+"/test", nil)
	want(t, res, http.StatusOK, "")
	var r testResult
	res.Decode(&r)
	return r
}

func TestS15_SMTP_1_Settings(t *testing.T) {
	t.Parallel()
	h, s, _ := smtpHub(t)
	if v := settingsOf(t, s.Adm); v.Host != "" || v.Port != 587 || v.Security != "starttls" || v.DailyLimit != 300 || v.Password != "" {
		t.Fatalf("initial = %+v", v)
	}
	want(t, s.Dev.Do(http.MethodGet, smtpPath, nil), http.StatusForbidden, "")
	for field, bad := range map[string]map[string]any{
		"host": {"host": "smtp example"}, "port": {"port": 0}, "security": {"security": "ssl"},
		"from": {"from": "Watchet <a@example.com>"}, "daily_limit": {"daily_limit": 10001},
		"password": {"password": "••••"},
	} {
		body := smtpBody(300)
		for k, v := range bad {
			body[k] = v
		}
		res := saveSMTP(s.Adm, body)
		want(t, res, http.StatusBadRequest, "validation")
		if !res.Contains(`"` + field + `"`) {
			t.Errorf("%s: %s", field, res.Body())
		}
	}
	noPassword := smtpBody(300)
	delete(noPassword, "password")
	want(t, saveSMTP(s.Adm, noPassword), http.StatusBadRequest, "validation")

	res := saveSMTP(s.Adm, smtpBody(300))
	want(t, res, http.StatusOK, "")
	if res.Contains(smtpPassword) {
		t.Fatal("PUT answered the password")
	}
	v := settingsOf(t, s.Adm)
	if v.Host != email.FakeHost || v.User != "watchet" || v.Password != "••••" || v.From != "alerts@example.com" {
		t.Fatalf("saved = %+v", v)
	}
	stored := h.Read(t, `SELECT smtp_password FROM settings`)
	sealed := stored[0]["smtp_password"].(string)
	if sealed == "" || strings.Contains(sealed, smtpPassword) {
		t.Fatalf("stored password %q", sealed)
	}
	// An omitted password keeps the stored one; the audit names only the changed fields.
	want(t, saveSMTP(s.Adm, noPassword), http.StatusOK, "")
	limit := smtpBody(500)
	delete(limit, "password")
	want(t, saveSMTP(s.Adm, limit), http.StatusOK, "")
	if again := h.Read(t, `SELECT smtp_password FROM settings`); again[0]["smtp_password"] != sealed {
		t.Fatal("an omitted password changed the stored one")
	}
	audit := h.Read(t, `SELECT meta FROM audit_log WHERE action = 'smtp.update' ORDER BY id`)
	if len(audit) != 2 || !strings.Contains(audit[0]["meta"].(string), `"fields":["from","host","password","user"]`) ||
		!strings.Contains(audit[1]["meta"].(string), `"fields":["daily_limit"]`) {
		t.Fatalf("audit = %v", audit)
	}
	for _, row := range h.Read(t, `SELECT meta FROM audit_log`) {
		if meta, _ := row["meta"].(string); strings.Contains(meta, smtpPassword) {
			t.Fatal("the audit holds the password")
		}
	}
	// No user clears the password.
	anonymous := smtpBody(500)
	anonymous["user"] = ""
	delete(anonymous, "password")
	want(t, saveSMTP(s.Adm, anonymous), http.StatusOK, "")
	if v := settingsOf(t, s.Adm); v.User != "" || v.Password != "" {
		t.Fatalf("without a user = %+v", v)
	}
	want(t, s.Adm.Do(http.MethodDelete, smtpPath, nil, apptest.Confirm("smtp.delete", "global")), http.StatusNoContent, "")
	if v := settingsOf(t, s.Adm); v.Host != "" || v.From != "" || v.DailyLimit != 500 {
		t.Fatalf("removed = %+v", v)
	}
	if n := h.Read(t, `SELECT 1 FROM audit_log WHERE action = 'smtp.delete'`); len(n) != 1 {
		t.Fatalf("delete audit = %v", n)
	}
}

// TestS15_SMTP_1_NewHostNeedsThePassword checks that the stored password goes only to the server it was entered
// for: a save that names another host must send the password again.
func TestS15_SMTP_1_NewHostNeedsThePassword(t *testing.T) {
	t.Parallel()
	h, s, _ := smtpHub(t)
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	sealed := h.Read(t, `SELECT smtp_password FROM settings`)[0]["smtp_password"]
	moved := smtpBody(300)
	delete(moved, "password")
	moved["host"] = "smtp.example.net"
	res := saveSMTP(s.Adm, moved)
	want(t, res, http.StatusBadRequest, "validation")
	if !res.Contains(`"password"`) || !res.Contains(`"reenter"`) {
		t.Fatalf("moved without a password: %s", res.Body())
	}
	if v := settingsOf(t, s.Adm); v.Host != email.FakeHost {
		t.Fatalf("a refused save changed the host: %+v", v)
	}
	port := smtpBody(300)
	delete(port, "password")
	port["port"] = 2525
	want(t, saveSMTP(s.Adm, port), http.StatusOK, "")
	if again := h.Read(t, `SELECT smtp_password FROM settings`)[0]["smtp_password"]; again != sealed {
		t.Fatal("a port change dropped the password")
	}
	moved["password"] = "another-password"
	want(t, saveSMTP(s.Adm, moved), http.StatusOK, "")
	if v := settingsOf(t, s.Adm); v.Host != "smtp.example.net" || v.Password != "••••" {
		t.Fatalf("moved with a password: %+v", v)
	}
}

// Saving and removing the settings need the password, and the authenticator code of an admin with two-factor
// sign-in on; without them nothing changes. The audit names the servers, never the user or the password.
func TestS15_SMTP_4_ChangesAreConfirmed(t *testing.T) {
	t.Parallel()
	h, s, f := smtpHub(t)
	want(t, s.Adm.Do(http.MethodPut, smtpPath, smtpBody(300)), http.StatusForbidden, "confirm_required")
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")

	moved := smtpBody(300)
	moved["host"], moved["port"], moved["user"], moved["password"] = "2001:db8::25", 465, "", ""
	want(t, s.Adm.Do(http.MethodPut, smtpPath, moved), http.StatusForbidden, "confirm_required")
	want(t, s.Adm.Do(http.MethodPut, smtpPath, moved, apptest.Confirm("smtp.delete", "global")), http.StatusForbidden, "confirm_invalid")
	want(t, s.Adm.Do(http.MethodDelete, smtpPath, nil), http.StatusForbidden, "confirm_required")
	// The test email takes a recipient only: it cannot name another server.
	want(t, s.Adm.Do(http.MethodPost, smtpPath+"/test", map[string]any{"to": "me@example.com", "host": "smtp.example.net"}),
		http.StatusBadRequest, "")
	if v := settingsOf(t, s.Adm); v.Host != email.FakeHost || v.User != "watchet" || len(f.Mails()) != 0 {
		t.Fatalf("an unconfirmed request had an effect: %+v, %d mails", v, len(f.Mails()))
	}

	secret, _ := h.EnableTOTP(s.Adm)
	for _, action := range []string{"smtp.update", "smtp.delete"} {
		want(t, s.Adm.Do(http.MethodPost, "/api/watchet/auth/confirm", map[string]string{
			"password": apptest.Password, "action": action, "target": "global",
		}), http.StatusForbidden, "totp_code_required")
	}
	want(t, s.Adm.Do(http.MethodPut, smtpPath, moved, apptest.ConfirmTOTP("smtp.update", "global", secret)), http.StatusOK, "")
	want(t, s.Adm.Do(http.MethodDelete, smtpPath, nil, apptest.ConfirmTOTP("smtp.delete", "global", secret)), http.StatusNoContent, "")

	audit := h.Read(t, `SELECT meta FROM audit_log WHERE action LIKE 'smtp.%' ORDER BY id`)
	servers := []string{
		`"server":{"from":"","to":"` + email.FakeHost + `:587"}`,
		`"server":{"from":"` + email.FakeHost + `:587","to":"[2001:db8::25]:465"}`,
		`"server":{"from":"[2001:db8::25]:465","to":""}`,
	}
	if len(audit) != len(servers) {
		t.Fatalf("audit = %v", audit)
	}
	for i, row := range audit {
		meta, _ := row["meta"].(string)
		if !strings.Contains(meta, servers[i]) || strings.Contains(meta, `"watchet"`) || strings.Contains(meta, smtpPassword) {
			t.Fatalf("audit row %d = %s", i, meta)
		}
	}
}

func TestS15_SMTP_2_TestEmail(t *testing.T) {
	t.Parallel()
	_, s, f := smtpHub(t)
	want(t, s.Adm.Do(http.MethodPost, smtpPath+"/test", map[string]string{"to": "me@example.com"}), http.StatusConflict, "smtp_off")
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	want(t, s.Adm.Do(http.MethodPost, smtpPath+"/test", map[string]string{"to": "not an address"}), http.StatusBadRequest, "validation")
	res := s.Adm.Do(http.MethodPost, smtpPath+"/test", map[string]string{"to": "me@example.com"})
	want(t, res, http.StatusOK, "")
	var r testResult
	res.Decode(&r)
	mails := f.Mails()
	if !r.OK || len(mails) != 1 || strings.Join(mails[0].To, ",") != "me@example.com" || mails[0].Pass != smtpPassword ||
		!strings.Contains(mails[0].Data, "Subject: Test notification") {
		t.Fatalf("test = %+v, mails %+v", r, mails)
	}
	if v := settingsOf(t, s.Adm); v.Sent24h != 0 {
		t.Fatalf("the admin's test counted: %d", v.Sent24h)
	}
	f.Refuse["gone@example.com"] = "550 5.1.1 no such user"
	res = s.Adm.Do(http.MethodPost, smtpPath+"/test", map[string]string{"to": "gone@example.com"})
	res.Decode(&r)
	if r.OK || r.Error != "email: 550 5.1.1 no such user" {
		t.Fatalf("refused test = %+v", r)
	}
}

func TestS15_SMTP_3_Configured(t *testing.T) {
	t.Parallel()
	_, s, _ := smtpHub(t)
	check := func(want bool) {
		t.Helper()
		var v struct {
			Configured bool `json:"configured"`
		}
		s.Obs.Do(http.MethodGet, "/api/watchet/smtp", nil).Decode(&v)
		if v.Configured != want {
			t.Fatalf("configured = %v, want %v", v.Configured, want)
		}
	}
	check(false)
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	check(true)
}

func TestS15_MAIL_1_ChannelNeedsSMTP(t *testing.T) {
	t.Parallel()
	_, s, _ := smtpHub(t)
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	body := map[string]any{"name": "Mail", "type": "email", "config": map[string]any{"to": []string{"ops@example.com"}}}
	want(t, s.Dev.Do(http.MethodPost, path, body), http.StatusConflict, "smtp_off")
	want(t, s.Adm.Do(http.MethodPost, "/api/watchet/hub/channels", body), http.StatusConflict, "smtp_off")
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	ch := createEmail(t, s.Dev, path, "ops@example.com", "night@example.com")
	if to, _ := ch.Config["to"].([]any); len(to) != 2 || to[0] != "ops@example.com" {
		t.Fatalf("config = %v", ch.Config)
	}
	res := s.Obs.Do(http.MethodGet, path+"/"+ch.ID, nil)
	want(t, res, http.StatusOK, "")
	if res.Contains("ops@example.com") {
		t.Fatalf("an observer sees the recipients: %s", res.Body())
	}
	res = s.Dev.Do(http.MethodPost, path, map[string]any{"name": "Bad", "type": "email", "config": map[string]any{"to": []string{"x"}}})
	want(t, res, http.StatusBadRequest, "validation")
	if !res.Contains(`"config.to"`) {
		t.Fatalf("field = %s", res.Body())
	}
}

func TestS15_LIM_1_Limits(t *testing.T) {
	t.Parallel()
	h, s, f := smtpHub(t)
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	h.Exec(t, `UPDATE workspaces SET limit_emails_day = 5 WHERE id = ?`, s.W.ID)
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	ch := createEmail(t, s.Dev, path, "a@example.com", "b@example.com", "c@example.com")
	if r := testSend(t, s.Dev, path+"/"+ch.ID); !r.OK {
		t.Fatalf("first = %+v", r)
	}
	if r := testSend(t, s.Dev, path+"/"+ch.ID); r.OK || r.Error != email.LimitWorkspace {
		t.Fatalf("over the workspace limit = %+v", r)
	}
	if len(f.Mails()) != 1 {
		t.Fatalf("mails = %d, want 1", len(f.Mails()))
	}
	rows := h.Read(t, `SELECT state, error, attempts FROM notifications_log WHERE channel_id = ? ORDER BY state`, ch.ID) // both have one time, and parallel tests share the ID source
	if len(rows) != 2 || rows[1]["state"] != "skipped" || rows[1]["error"] != email.LimitWorkspace || rows[1]["attempts"] != int64(0) {
		t.Fatalf("history = %v", rows)
	}

	// The hub's limit counts every scope: 3 sent plus 2 more pass 4.
	limit := smtpBody(4)
	delete(limit, "password")
	want(t, saveSMTP(s.Adm, limit), http.StatusOK, "")
	hub := createEmail(t, s.Adm, "/api/watchet/hub/channels", "x@example.com", "y@example.com")
	if r := testSend(t, s.Adm, "/api/watchet/hub/channels/"+hub.ID); r.OK || r.Error != email.LimitHub {
		t.Fatalf("over the hub limit = %+v", r)
	}

	// Concurrent sends never pass a limit together: five one-recipient channels against two emails left.
	h.Exec(t, `UPDATE workspaces SET limit_emails_day = 1000 WHERE id = ?`, s.W.ID)
	want(t, saveSMTP(s.Adm, func() map[string]any { b := smtpBody(5); delete(b, "password"); return b }()), http.StatusOK, "")
	var ids []string
	for i := range 5 {
		ids = append(ids, createEmail(t, s.Dev, path, string(rune('k'+i))+"@example.com").ID)
	}
	var wg sync.WaitGroup
	results := make([]testResult, len(ids))
	for i, id := range ids {
		wg.Go(func() { results[i] = testSend(t, s.Dev, path+"/"+id) })
	}
	wg.Wait()
	sent := 0
	for _, r := range results {
		switch {
		case r.OK:
			sent++
		case r.Error != email.LimitHub:
			t.Fatalf("result = %+v", r)
		}
	}
	if sent != 2 || settingsOf(t, s.Adm).Sent24h != 5 {
		t.Fatalf("sent %d, results %+v", sent, results)
	}
}

func TestS15_LIM_2_FailedAttemptsAreReleased(t *testing.T) {
	t.Parallel()
	h, s, f := smtpHub(t)
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	ch := createEmail(t, s.Dev, path, "gone@example.com")
	f.Refuse["gone@example.com"] = "550 5.1.1 no such user"
	if r := testSend(t, s.Dev, path+"/"+ch.ID); r.OK || r.Error != "email: 550 5.1.1 no such user" {
		t.Fatalf("refused = %+v", r)
	}
	if v := settingsOf(t, s.Adm); v.Sent24h != 0 {
		t.Fatalf("a failed attempt counted: %d", v.Sent24h)
	}
	delete(f.Refuse, "gone@example.com")
	if r := testSend(t, s.Dev, path+"/"+ch.ID); !r.OK {
		t.Fatalf("sent = %+v", r)
	}
	if v := settingsOf(t, s.Adm); v.Sent24h != 1 {
		t.Fatalf("sent_24h = %d, want 1", v.Sent24h)
	}
	h.Clock().Advance(24*time.Hour + time.Minute)
	if v := settingsOf(t, s.Adm); v.Sent24h != 0 {
		t.Fatalf("a day later sent_24h = %d", v.Sent24h)
	}
}

// TestS15_MAIL_4_RefusedRecipientIsNoted: the delivery is sent and says whom the server refused, the channel works.
func TestS15_MAIL_4_RefusedRecipientIsNoted(t *testing.T) {
	t.Parallel()
	h, s, f := smtpHub(t)
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	ch := createEmail(t, s.Dev, path, "ops@example.com", "gone@example.com")
	f.Refuse["gone@example.com"] = "550 5.1.1 <Gone@mail.example.com>: no such user"
	note := "email: refused 2 of 2 recipients: 550 5.1.1 <***>: no such user"
	if r := testSend(t, s.Dev, path+"/"+ch.ID); !r.OK || r.Error != note {
		t.Fatalf("test = %+v", r)
	}
	rows := h.Read(t, `SELECT n.state, n.error, c.last_status, c.last_error FROM notifications_log n
		JOIN notification_channels c ON c.id = n.channel_id WHERE c.id = ?`, ch.ID)
	if len(rows) != 1 || rows[0]["state"] != "sent" || rows[0]["error"] != note || rows[0]["last_status"] != "ok" || rows[0]["last_error"] != "" {
		t.Fatalf("delivery and channel = %v", rows)
	}
	if v := settingsOf(t, s.Adm); v.Sent24h != 2 {
		t.Fatalf("sent_24h = %d, want 2", v.Sent24h)
	}
}

// TestS1_ENG_18_LastResortNeedsNoDatabase: the message that the database takes no writes goes out by email although the
// email limits are counted in that database.
func TestS1_ENG_18_LastResortNeedsNoDatabase(t *testing.T) {
	t.Parallel()
	smtp := email.NewFakeSMTP(t, "starttls", "PLAIN", "LOGIN")
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithSMTP(smtp.Network),
		apptest.WithEnv(map[string]string{"WATCHET_MIN_FREE_MB": "1048576", "WATCHET_BACKUP_MIN_FREE_GB": "2000"}))
	s := h.Seed()
	want(t, saveSMTP(s.Adm, smtpBody(100)), http.StatusOK, "")
	createEmail(t, s.Adm, "/api/watchet/hub/channels", "admin@example.com")
	if err := h.RunJob("disk_check"); err == nil {
		t.Skip("more than 1 TiB is free here, so no component of the hub fails")
	}
	for _, table := range []string{"incidents", "email_sends"} {
		h.Exec(t, "CREATE TRIGGER refuse_"+table+" BEFORE INSERT ON "+table+" BEGIN SELECT RAISE(ABORT, 'fixture failure'); END")
	}
	for range 3 {
		if err := h.RunJob("health_probe"); err != nil {
			t.Fatal(err)
		}
	}
	// A refused email is not taken for a sent one: the next run tries again.
	smtp.Refuse["admin@example.com"] = "451 4.3.0 try again later"
	for _, want := range []int{0, 1} {
		before := len(smtp.Mails())
		if err := h.RunJob("alerting_hub_health"); err == nil {
			t.Fatal("the job hid that it could not write")
		}
		if got := len(smtp.Mails()) - before; got != want {
			t.Fatalf("mails about the failing database = %d, want %d", got, want)
		}
		delete(smtp.Refuse, "admin@example.com")
	}
}

func TestS15_LIM_3_QuotaAndUsage(t *testing.T) {
	t.Parallel()
	_, s, _ := smtpHub(t)
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	var limits struct {
		Limits map[string]int `json:"limits"`
	}
	s.Adm.Do(http.MethodGet, "/api/watchet/workspaces/"+s.W.ID+"/limits", nil).Decode(&limits)
	if limits.Limits[email.Quota] != 100 {
		t.Fatalf("limits = %v", limits.Limits)
	}
	path := "/api/watchet/w/" + s.W.Slug + "/channels"
	ch := createEmail(t, s.Dev, path, "a@example.com", "b@example.com")
	if r := testSend(t, s.Dev, path+"/"+ch.ID); !r.OK {
		t.Fatalf("send = %+v", r)
	}
	var summary struct {
		Usage map[string]int64 `json:"usage"`
	}
	s.Obs.Do(http.MethodGet, "/api/watchet/w/"+s.W.Slug+"/dashboard/summary", nil).Decode(&summary)
	if summary.Usage[email.Quota] != 2 {
		t.Fatalf("usage = %v", summary.Usage)
	}
}

// TestS1_DSH_3_NoticeStaysUntilDelivered: a mandatory notice whose sends failed shows on the dashboard, also after
// the mail server is back, and one that arrived does not.
func TestS1_DSH_3_NoticeStaysUntilDelivered(t *testing.T) {
	t.Parallel()
	f := email.NewFakeSMTP(t, "starttls", "PLAIN", "LOGIN")
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithSMTP(f.Network), apptest.WithTestSource(), apptest.WithFakeNet(true))
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	createEmail(t, s.Dev, base+"/channels", "a@example.com")
	notify := func(source, state string) {
		t.Helper()
		body := map[string]any{"source_id": source, "name": source, "kind": "test_notice", "severity": "info", "reason": source}
		want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/notify", body), http.StatusOK, "")
		for range 600 {
			rows := h.Read(t, `SELECT n.state FROM notifications_log n JOIN incidents i ON i.id = n.incident_id WHERE i.source_id = ?`, source)
			if len(rows) == 1 && rows[0]["state"] == state {
				return
			}
			h.Clock().Advance(time.Second)
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("the notice about %s did not become %s", source, state)
	}
	notices := func() []string {
		t.Helper()
		var summary struct {
			Notices []struct{ Reason string } `json:"notices"`
		}
		s.Obs.Do(http.MethodGet, base+"/dashboard/summary", nil).Decode(&summary)
		var out []string
		for _, n := range summary.Notices {
			out = append(out, n.Reason)
		}
		return out
	}
	notify("arrived", "sent")
	if got := notices(); len(got) != 0 {
		t.Fatalf("notices after a delivery = %v", got)
	}
	want(t, s.Adm.Do(http.MethodDelete, smtpPath, nil, apptest.Confirm("smtp.delete", "global")), http.StatusNoContent, "")
	notify("lost", "failed")
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	if got := notices(); len(got) != 1 || got[0] != "lost" {
		t.Fatalf("notices after a failed delivery = %v", got)
	}
}

// TestS15_LIM_4_OneObjectKeepsToItsShare: the emails about one object stop at half of the workspace's limit, so an
// object that keeps failing and recovering leaves the rest to the others.
func TestS15_LIM_6_QuietObjectsHaveARest(t *testing.T) {
	t.Parallel()
	f := email.NewFakeSMTP(t, "starttls", "PLAIN", "LOGIN")
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithSMTP(f.Network), apptest.WithTestSource(), apptest.WithFakeNet(true))
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	h.Exec(t, `UPDATE workspaces SET limit_emails_day = 10 WHERE id = ?`, s.W.ID)
	createEmail(t, s.Dev, base+"/channels", "a@example.com")
	h.Exec(t, `INSERT INTO email_sends (id, workspace_id, source, recipients, sent_ms) VALUES ('a', ?1, 'test:noisy', 4, ?2), ('b', ?1, 'test:other', 5, ?2)`,
		s.W.ID, h.Clock().Now().UnixMilli())
	for source, result := range map[string]string{"noisy": "skipped " + email.LimitWorkspace, "quiet": "sent "} {
		body := map[string]any{"source_id": source, "name": source, "kind": "test_down", "severity": "warning", "reason": "down"}
		want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/open", body), http.StatusOK, "")
		got := ""
		for range 1500 {
			rows := h.Read(t, `SELECT n.state, n.error FROM notifications_log n JOIN incidents i ON i.id = n.incident_id WHERE i.source_id = ?`, source)
			if rows[0]["state"] != "pending" {
				got = rows[0]["state"].(string) + " " + rows[0]["error"].(string)
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if got != result {
			t.Fatalf("%s = %q, want %q", source, got, result)
		}
	}
}

func TestS15_LIM_4_OneObjectKeepsToItsShare(t *testing.T) {
	t.Parallel()
	f := email.NewFakeSMTP(t, "starttls", "PLAIN", "LOGIN")
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithSMTP(f.Network), apptest.WithTestSource(), apptest.WithFakeNet(true))
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	h.Exec(t, `UPDATE workspaces SET limit_emails_day = 12 WHERE id = ?`, s.W.ID)
	createEmail(t, s.Dev, base+"/channels", "a@example.com", "b@example.com")
	last := func(action, source string) string {
		t.Helper()
		body := map[string]any{"source_id": source, "name": source, "kind": "test_down", "severity": "warning", "reason": "down"}
		want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/"+action, body), http.StatusOK, "")
		for range 1500 {
			rows := h.Read(t, `SELECT state, error FROM notifications_log ORDER BY created DESC, id DESC LIMIT 1`)
			if rows[0]["state"] != "pending" {
				h.Clock().Advance(time.Second) // the next message sorts after this one
				return rows[0]["state"].(string) + " " + rows[0]["error"].(string)
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("the message was not handled")
		return ""
	}
	// The third message uses up the share. The end of that outage goes out over it, the next one stays silent whole.
	for i, action := range []string{"open", "resolve", "open", "resolve"} {
		if got := last(action, "flapping"); got != "sent " {
			t.Fatalf("message %d = %s", i+1, got)
		}
	}
	// The incident opens again, as one that flips all the time does; nobody hears of that, so nobody hears of its end.
	h.Exec(t, `UPDATE incidents SET state = 'open', resolved_ms = NULL WHERE id = (SELECT max(id) FROM incidents)`)
	for _, action := range []string{"resolve", "open"} {
		if got := last(action, "flapping"); got != "skipped "+email.LimitSource {
			t.Fatalf("%s over the object's share = %s", action, got)
		}
	}
	if got := last("open", "quiet"); got != "sent " {
		t.Fatalf("another object = %s", got)
	}
}

// TestS15_LIM_4_SummariesKeepToTheShare: an object that changes state so often that its alerts are folded into
// summaries must not take the rest of the workspace's limit with them.
func TestS15_LIM_4_SummariesKeepToTheShare(t *testing.T) {
	t.Parallel()
	f := email.NewFakeSMTP(t, "starttls", "PLAIN", "LOGIN")
	h := apptest.New(t, apptest.WithAdmin(), apptest.WithSMTP(f.Network), apptest.WithTestSource(), apptest.WithFakeNet(true))
	s := h.Seed()
	base := "/api/watchet/w/" + s.W.Slug
	want(t, saveSMTP(s.Adm, smtpBody(300)), http.StatusOK, "")
	h.Exec(t, `UPDATE workspaces SET limit_emails_day = 20 WHERE id = ?`, s.W.ID)
	createEmail(t, s.Dev, base+"/channels", "a@example.com")
	alert := func(action, source string) {
		t.Helper()
		body := map[string]any{"source_id": source, "name": source, "kind": "test_down", "severity": "warning", "reason": "down"}
		want(t, s.Dev.Do(http.MethodPost, base+"/t-alert/"+action, body), http.StatusOK, "")
		for try := range 1500 {
			due := h.Read(t, `SELECT count(*) AS n FROM notifications_log WHERE state = 'pending' AND next_attempt_ms <= ?`,
				h.Clock().Now().UnixMilli())
			if due[0]["n"] == int64(0) {
				return
			}
			if try%50 == 49 {
				h.Clock().Advance(time.Second) // the sender was busy when the row came: only its next tick finds it
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the messages were not handled")
	}
	// 24 changes a minute for two minutes: 10 emails a minute may be about the object, the rest becomes summaries.
	for i := range 48 {
		alert([]string{"open", "resolve"}[i%2], "flapping")
		h.Clock().Advance(2500 * time.Millisecond)
	}
	if rows := h.Read(t, `SELECT count(*) AS n FROM notifications_log WHERE event = 'summary' AND error = ?`, email.LimitSource); rows[0]["n"] == int64(0) {
		t.Fatal("no summary was held to the object's share")
	}
	alert("open", "quiet")
	rows := h.Read(t, `SELECT state, error FROM notifications_log WHERE title LIKE '%quiet%' ORDER BY id DESC LIMIT 1`)
	if len(rows) != 1 || rows[0]["state"] != "sent" {
		t.Fatalf("the alert about another object = %v", rows)
	}
}

// TestS15_LIM_5_HubReserve: workspaces leave a tenth of the hub's daily limit to the hub's own alerts.
func TestS15_LIM_5_HubReserve(t *testing.T) {
	t.Parallel()
	h, s, _ := smtpHub(t)
	want(t, saveSMTP(s.Adm, smtpBody(20)), http.StatusOK, "")
	h.Exec(t, `UPDATE workspaces SET limit_emails_day = 1000 WHERE id = ?`, s.W.ID)
	path, hubPath := "/api/watchet/w/"+s.W.Slug+"/channels", "/api/watchet/hub/channels"
	nine := createEmail(t, s.Dev, path, "a@example.com", "b@example.com", "c@example.com", "d@example.com",
		"e@example.com", "f@example.com", "g@example.com", "h@example.com", "i@example.com")
	one := createEmail(t, s.Dev, path, "a@example.com")
	hub := createEmail(t, s.Adm, hubPath, "x@example.com")
	// The hub's own emails use the reserve first.
	if r := testSend(t, s.Adm, hubPath+"/"+hub.ID); !r.OK {
		t.Fatalf("the first hub alert = %+v", r)
	}
	for range 2 {
		if r := testSend(t, s.Dev, path+"/"+nine.ID); !r.OK {
			t.Fatalf("within the workspaces' part = %+v", r)
		}
	}
	if r := testSend(t, s.Dev, path+"/"+one.ID); r.OK || r.Error != email.LimitHub {
		t.Fatalf("a workspace took the reserve: %+v", r)
	}
	if r := testSend(t, s.Adm, hubPath+"/"+hub.ID); !r.OK {
		t.Fatalf("a hub alert from the reserve = %+v", r)
	}
	if r := testSend(t, s.Adm, hubPath+"/"+hub.ID); r.OK || r.Error != email.LimitHub {
		t.Fatalf("over the whole limit = %+v", r)
	}
}
