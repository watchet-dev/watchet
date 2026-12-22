package email

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

const (
	root        = "/api/watchet"
	testTimeout = 15 * time.Second
	maxLimit    = 10000
)

// Routes serves the SMTP settings (S15-SMTP-1…4).
type Routes struct {
	Email  *Service
	Access *access.Service
}

// The confirmed actions: they decide where every workspace's email goes, and whether it goes at all (S15-SMTP-4).
const (
	updateAction = "smtp.update"
	deleteAction = "smtp.delete"
)

// Register adds the actions and mounts the routes.
func (a *Routes) Register(r *httpx.Router) error {
	for _, name := range []string{updateAction, deleteAction} {
		if err := a.Access.RegisterAction(access.Action{Name: name, Policy: access.Admin, Write: true, Confirm: true, Code: true}); err != nil {
			return err
		}
	}
	r.Handle("GET "+root+"/hub/smtp", access.Admin, a.get)
	r.Handle("PUT "+root+"/hub/smtp", access.Admin, a.put, httpx.Confirm(updateAction))
	r.Handle("DELETE "+root+"/hub/smtp", access.Admin, a.remove, httpx.Confirm(deleteAction))
	r.Handle("POST "+root+"/hub/smtp/test", access.Admin, a.test)
	r.Handle("GET "+root+"/smtp", access.Session, a.configured)
	return nil
}

// SettingsView is the admin view of the SMTP settings; the password is masked.
type SettingsView struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Security   string `json:"security"`
	User       string `json:"user"`
	Password   string `json:"password"`
	From       string `json:"from"`
	DailyLimit int    `json:"daily_limit"`
	Sent24h    int64  `json:"sent_24h"`
}

func (s *Service) view(ctx context.Context, q db.Querier) (SettingsView, error) {
	stored, err := settings.GetSMTP(ctx, q)
	if err != nil {
		return SettingsView{}, err
	}
	out := SettingsView{
		Host: stored.Host, Port: stored.Port, Security: stored.Security, User: stored.User, From: stored.From,
		DailyLimit: stored.DailyLimit,
	}
	if stored.Password != "" {
		out.Password = secrets.MaskPrefix
	}
	out.Sent24h, err = sent(ctx, q, nil, s.clock.Now().Add(-window))
	return out, err
}

func (a *Routes) get(w http.ResponseWriter, r *http.Request) error {
	out, err := a.Email.view(r.Context(), a.Email.db.Reader())
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

func (a *Routes) configured(w http.ResponseWriter, r *http.Request) error {
	ok, err := Configured(r.Context(), a.Email.db.Reader())
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Configured bool `json:"configured"`
	}{ok})
}

// hostPattern is a DNS host name, letters, digits and hyphens in dot-separated labels.
var hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

type putBody struct {
	Host       string  `json:"host"`
	Port       int     `json:"port"`
	Security   string  `json:"security"`
	User       string  `json:"user"`
	Password   *string `json:"password"`
	From       string  `json:"from"`
	DailyLimit int     `json:"daily_limit"`
}

func (b putBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	host := strings.TrimSpace(b.Host)
	if _, err := netip.ParseAddr(host); err != nil && (len(host) > 253 || !hostPattern.MatchString(host)) {
		f.Add("host", &httpx.FieldError{Code: "invalid", Message: "expected a host name or an IP address"})
	}
	if b.Port < 1 || b.Port > 65535 {
		f.Add("port", &httpx.FieldError{Code: "out_of_range", Message: "expected 1 to 65535"})
	}
	if b.Security != "starttls" && b.Security != "tls" {
		f.Add("security", &httpx.FieldError{Code: "invalid", Message: "expected starttls or tls"})
	}
	if len(b.User) > 254 || strings.ContainsAny(b.User, "\r\n") {
		f.Add("user", &httpx.FieldError{Code: "invalid", Message: "expected at most 254 characters on one line"})
	}
	if b.Password != nil && (len(*b.Password) > 512 || strings.HasPrefix(*b.Password, secrets.MaskPrefix)) {
		f.Add("password", &httpx.FieldError{Code: "invalid", Message: "send a new password or omit the field"})
	}
	if !Address(strings.TrimSpace(b.From)) {
		f.Add("from", &httpx.FieldError{Code: "invalid", Message: "expected an email address"})
	}
	if b.DailyLimit < 0 || b.DailyLimit > maxLimit {
		f.Add("daily_limit", &httpx.FieldError{Code: "out_of_range", Message: "expected 0 to 10000"})
	}
	return f
}

type serverChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type changedMeta struct {
	Fields []string     `json:"fields,omitempty"`
	Server serverChange `json:"server"`
}

// hostPort is the server as the audit names it, "" without one.
func hostPort(s settings.SMTP) string {
	if s.Host == "" {
		return ""
	}
	return net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
}

func (a *Routes) put(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[putBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	s := a.Email
	next := settings.SMTP{
		Host: strings.TrimSpace(b.Host), Port: b.Port, Security: b.Security, User: b.User,
		From: strings.TrimSpace(b.From), DailyLimit: b.DailyLimit,
	}
	var sealed string
	if b.Password != nil && *b.Password != "" && b.User != "" {
		if sealed, err = s.keys.Seal(sealedTable, sealedColumn, settingsRowID, []byte(*b.Password)); err != nil {
			return err
		}
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, updateAction, ""); err != nil {
			return err
		}
		current, err := settings.GetSMTP(ctx, tx)
		if err != nil {
			return err
		}
		// The stored password goes only to the server it was entered for.
		if next.User != "" && sealed == "" && current.Password != "" && !strings.EqualFold(current.Host, next.Host) {
			return &httpx.Error{
				Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
				Fields: httpx.FieldErrors{"password": {Code: "reenter", Message: "enter the password again for the new server"}},
			}
		}
		switch {
		case next.User == "":
			next.Password = ""
		case sealed != "":
			next.Password = sealed
		default:
			next.Password = current.Password
		}
		if next.User != "" && next.Password == "" {
			return &httpx.Error{
				Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
				Fields: httpx.FieldErrors{"password": {Code: "required", Message: "enter the password of this user"}},
			}
		}
		if err := a.Access.RequireConfirm(ctx, tx, updateAction, settingsRowID); err != nil {
			return err
		}
		fields := changed(current, next, sealed != "")
		if len(fields) == 0 {
			return nil
		}
		if err := settings.SetSMTP(ctx, tx, next); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: updateAction, TargetType: "settings", TargetID: settingsRowID,
			Meta: changedMeta{Fields: fields, Server: serverChange{From: hostPort(current), To: hostPort(next)}},
		})
	})
	if err != nil {
		return err
	}
	return a.get(w, r)
}

// changed names the fields a save changes, for the audit; of their values it holds only the server's address.
func changed(from, to settings.SMTP, newPassword bool) []string {
	var fields []string
	for _, f := range []struct {
		name string
		diff bool
	}{
		{"host", from.Host != to.Host},
		{"port", from.Port != to.Port},
		{"security", from.Security != to.Security},
		{"user", from.User != to.User},
		{"password", newPassword || from.Password != to.Password},
		{"from", from.From != to.From},
		{"daily_limit", from.DailyLimit != to.DailyLimit},
	} {
		if f.diff {
			fields = append(fields, f.name)
		}
	}
	slices.Sort(fields)
	return fields
}

func (a *Routes) remove(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	err := a.Email.db.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, deleteAction, ""); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, deleteAction, settingsRowID); err != nil {
			return err
		}
		current, err := settings.GetSMTP(ctx, tx)
		if err != nil {
			return err
		}
		if current.Host == "" {
			return nil
		}
		cleared := settings.SMTP{Port: current.Port, Security: current.Security, DailyLimit: current.DailyLimit}
		if err := settings.SetSMTP(ctx, tx, cleared); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: deleteAction, TargetType: "settings", TargetID: settingsRowID,
			Meta: changedMeta{Server: serverChange{From: hostPort(current)}},
		})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type testBody struct {
	To string `json:"to"`
}

func (b testBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	if !Address(strings.TrimSpace(b.To)) {
		f.Add("to", &httpx.FieldError{Code: "invalid", Message: "expected an email address"})
	}
	return f
}

// test sends the test notification with the stored settings (S15-SMTP-2); it counts against no limit.
func (a *Routes) test(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[testBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	s := a.Email
	user, _ := access.UserFrom(ctx)
	if err := s.quota.AllowAction(user.ID, "channels.test"); err != nil {
		return err
	}
	server, err := s.server(ctx, s.db.Reader())
	if errors.Is(err, ErrOff) {
		return &httpx.Error{Status: http.StatusConflict, Code: "smtp_off", Message: "the hub has no SMTP settings"}
	}
	result := notify.TestResult{}
	if err == nil {
		now := s.clock.Now()
		l := alerttext.New(user.Lang, user.TZ)
		title, body := l.Test("", now)
		m := notify.Message{Event: "test", Title: title, Body: body, At: now, Lang: l.Lang()}
		to := []string{strings.TrimSpace(b.To)}
		var msg []byte
		if msg, err = Compose(server.From, to, m, now); err == nil {
			call, cancel := clock.WithTimeout(ctx, s.clock, testTimeout)
			_, err = server.deliver(call, s.network, to, msg)
			cancel()
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		result.Error = err.Error()
	} else {
		result.OK = true
	}
	return httpx.JSON(w, http.StatusOK, result)
}
