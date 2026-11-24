//go:build itest

package acceptance

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/test/hubtest"
)

func TestS0_A15_S0_RED_7_Canaries(t *testing.T) {
	suffix := rand.Text()
	password := "Canary-Pass-" + suffix
	metrics := "canary-metrics-" + suffix
	heartbeat := "/canary-hb-" + suffix
	h := hubtest.New(t, "watchet")
	h.Env = []string{"WATCHET_METRICS_TOKEN=" + metrics, "WATCHET_HEARTBEAT_URL=https://127.0.0.1" + heartbeat}
	h.StartReady(3 * time.Second)
	code := h.SetupCode()
	all := [][]byte{[]byte(code), []byte(password), []byte(metrics), []byte(heartbeat)}
	dbSecrets := [][]byte{[]byte(password), []byte(code)}
	type result struct {
		body    []byte
		allowed string
		path    string
	}
	var results []result
	do := func(c *http.Client, method, path string, payload any, status int, headers ...string) hubtest.Response {
		t.Helper()
		r := h.Do(c, method, path, payload, headers...).Want(t, status, "")
		results = append(results, result{body: r.Body, path: path})
		return r
	}
	record := func(raw string, inResponse bool) {
		t.Helper()
		if raw == "" {
			t.Fatal("issued canary is empty")
		}
		all = append(all, []byte(raw))
		dbSecrets = append(dbSecrets, []byte(raw))
		if inResponse {
			results[len(results)-1].allowed = raw
		}
	}

	admin := h.Client()
	do(admin, "GET", api+"/me", nil, 503)
	do(admin, "GET", api+"/setup/status", nil, 200)
	wrong := "ABCD-EFGH-JKMN"
	if wrong == code {
		wrong = "NPQR-STVW-XYZA"
	}
	do(admin, "POST", api+"/setup", hubtest.SetupBody(wrong, password), 403)
	setup := do(admin, "POST", api+"/setup", hubtest.SetupBody(code, password), 201)
	record(sessionCookie(t, setup).Value, false)
	do(admin, "GET", api+"/setup/status", nil, 200)
	do(admin, "POST", api+"/setup", hubtest.SetupBody(code, password), 403)
	do(admin, "GET", api+"/me", nil, 200)
	beforeRestart := h.Logs()
	h.Stop()
	h.StartReady(3 * time.Second)
	do(admin, "GET", api+"/me", nil, 200)
	signedIn := h.Client()
	do(signedIn, "POST", api+"/auth/login", map[string]string{"email": hubtest.Email, "password": "wrong-" + password}, 400)
	login := do(signedIn, "POST", api+"/auth/login", map[string]string{"email": hubtest.Email, "password": password}, 200)
	record(sessionCookie(t, login).Value, false)
	var sessions struct {
		Items []struct {
			ID      string
			Current bool
		}
	}
	do(signedIn, "GET", api+"/auth/sessions", nil, 200).Decode(t, &sessions)
	for _, session := range sessions.Items {
		if !session.Current {
			do(signedIn, "DELETE", api+"/auth/sessions/"+session.ID, nil, 204)
		}
	}
	do(admin, "GET", api+"/me", nil, 401)
	admin = signedIn

	var w workspace
	do(admin, "POST", api+"/workspaces", map[string]string{"name": "Canary workspace", "slug": "canary"}, 201).Decode(t, &w)
	const email = "canary-observer@acceptance.test"
	issue := func(action, target string) string {
		t.Helper()
		var confirm struct {
			Token string `json:"confirm_token"`
		}
		payload := map[string]string{"password": password, "action": action, "target": target}
		do(admin, "POST", api+"/auth/confirm", payload, 200).Decode(t, &confirm)
		record(confirm.Token, true)
		return confirm.Token
	}
	confirm := issue("invite.create", w.ID)
	invites := api + "/w/" + w.Slug + "/invites"
	token := inviteToken(h, do(admin, "POST", invites, map[string]string{"email": email, "role": "observer"}, 201,
		"X-Watchet-Confirm", confirm))
	record(token, true)
	obs := h.Client()
	do(obs, "POST", api+"/join/view", map[string]string{"token": token}, 200)
	joined := do(obs, "POST", api+"/join/accept", joinBody(token, password), 201)
	record(sessionCookie(t, joined).Value, false)
	do(obs, "GET", api+"/w/"+w.Slug+"/members", nil, 200)
	do(obs, "POST", invites, map[string]string{"email": email, "role": "observer"}, 403)
	do(obs, "GET", api+"/w/initial/members", nil, 404)
	do(h.Client(), "POST", api+"/join/accept", joinBody(token, password), 410)
	do(admin, "GET", api+"/w/"+w.Slug+"/audit", nil, 200)
	var observer struct{ User struct{ ID string } }
	do(obs, "GET", api+"/me", nil, 200).Decode(t, &observer)
	disable := issue("user.status", observer.User.ID)
	do(admin, "PATCH", api+"/users/"+observer.User.ID, map[string]bool{"disabled": true}, 200, "X-Watchet-Confirm", disable)
	do(obs, "GET", api+"/me", nil, 401)
	do(obs, "POST", api+"/auth/login", map[string]string{"email": email, "password": password}, 400)

	third := h.Client()
	record(sessionCookie(t, do(third, "POST", api+"/auth/login", map[string]string{"email": hubtest.Email, "password": password}, 200)).Value, false)
	newPassword := "Canary-Pass-" + rand.Text()
	all, dbSecrets = append(all, []byte(newPassword)), append(dbSecrets, []byte(newPassword))
	do(admin, "POST", api+"/account/password", map[string]string{"current": password, "new": newPassword}, 204)
	do(third, "GET", api+"/me", nil, 401)
	do(third, "POST", api+"/auth/login", map[string]string{"email": hubtest.Email, "password": password}, 400)
	record(sessionCookie(t, do(third, "POST", api+"/auth/login", map[string]string{"email": hubtest.Email, "password": newPassword}, 200)).Value, false)
	do(admin, "PATCH", api+"/account", map[string]string{password: "unknown field"}, 400)
	do(admin, "PATCH", api+"/account", []byte(`{"name":"`+strings.Repeat(password, 2048)+`"}`), 413)
	do(admin, "POST", invites, map[string]string{"email": "fresh-observer@acceptance.test", "role": "observer"},
		403, "X-Watchet-Confirm", "malformed-"+password)
	do(admin, "GET", api+"/system", nil, 200)
	do(h.Client(), "GET", api+"/self/metrics", nil, 200, "Authorization", "Bearer "+metrics)
	var backup struct{ Name string }
	do(admin, "POST", api+"/self-backups", nil, 201).Decode(t, &backup)

	do(admin, "POST", api+"/auth/logout-all", nil, 204)
	do(admin, "GET", api+"/me", nil, 401)
	do(third, "GET", api+"/me", nil, 401)
	logs := beforeRestart + h.Logs()
	if count := strings.Count(logs, code); count != 1 {
		t.Errorf("setup code appeared %d times in logs, want once", count)
	}
	refuseCanaries(t, "logs", []byte(logs), all[1:]...)
	for _, response := range results {
		for index, secret := range all {
			if string(secret) != response.allowed && bytes.Contains(response.body, secret) {
				t.Errorf("canary index %d in response %s", index, response.path)
			}
		}
	}
	dbQuery(t, h.Dir, func(ctx context.Context, q db.Querier) (err error) {
		rows, err := q.QueryContext(ctx, "SELECT actor,ip,coalesce(workspace_id,''),action,target_type,target_id,meta FROM audit_log")
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, rows.Close()) }()
		for rows.Next() {
			fields := make([]string, 7)
			err := rows.Scan(&fields[0], &fields[1], &fields[2], &fields[3], &fields[4], &fields[5], &fields[6])
			if err != nil {
				return err
			}
			refuseCanaries(t, "audit_log", []byte(strings.Join(fields, "\n")), all...)
		}
		return rows.Err()
	})
	for _, name := range []string{"watchet.db", "watchet.db-wal"} {
		data := mustRead(t, filepath.Join(h.Dir, name))
		refuseCanaries(t, name, data, dbSecrets...)
	}
	keys := keyCanaries(t, mustRead(t, filepath.Join(h.Dir, "encryption.key")))
	readArchive(t, filepath.Join(h.Dir, "backups", backup.Name), append(dbSecrets, keys...)...)
	h.Stop()
}
