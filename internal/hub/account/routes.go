package account

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

const prefix = "/api/watchet"

// maxSignInBody fits the longest email and password, also when every character is escaped.
const maxSignInBody = 8 << 10

// Routes holds the dependencies for account handlers.
type Routes struct {
	Auth    *auth.Service
	Access  *access.Service
	DB      *db.DB
	Clock   clock.Clock
	Origins func() (string, string)
}

// Register adds the Stage 0 account and authentication routes.
func (a Routes) Register(r *httpx.Router) {
	r.Handle("POST "+prefix+"/auth/login", access.Public, a.login, httpx.BodyLimit(maxSignInBody))
	r.Handle("POST "+prefix+"/auth/logout", access.Session, a.logout)
	r.Handle("POST "+prefix+"/auth/logout-all", access.Session, a.logoutAll)
	r.Handle("GET "+prefix+"/auth/sessions", access.Session, a.sessions)
	r.Handle("DELETE "+prefix+"/auth/sessions/{id}", access.Session, a.revoke)
	r.Handle("POST "+prefix+"/auth/confirm", access.Session, a.confirm)
	r.Handle("GET "+prefix+"/me", access.Session, a.me)
	r.Handle("PATCH "+prefix+"/account", access.Session, a.update)
	r.Handle("POST "+prefix+"/account/password", access.Session, a.password)
	r.Handle("POST "+prefix+"/auth/login/totp", access.Public, a.loginCode, httpx.BodyLimit(maxSignInBody))
	r.Handle("GET "+prefix+"/account/totp", access.Session, a.totpStatus)
	r.Handle("POST "+prefix+"/account/totp/setup", access.Session, a.totpSetup)
	r.Handle("POST "+prefix+"/account/totp/enable", access.Session, a.totpEnable)
	r.Handle("POST "+prefix+"/account/totp/disable", access.Session, a.totpDisable)
	r.Handle("POST "+prefix+"/account/totp/recovery-codes", access.Session, a.totpRecoveryCodes)
	r.Handle("GET "+prefix+"/account/tokens", access.Session, a.tokens)
	r.Handle("POST "+prefix+"/account/tokens", access.Session, a.createToken, httpx.Confirm("token.create"), httpx.BodyLimit(4<<10))
	r.Handle("DELETE "+prefix+"/account/tokens/{id}", access.Session, a.revokeToken)
	ws := r.Workspace(prefix + "/w/{ws}")
	ws.Handle("GET /tokens", access.Owner, a.workspaceTokens)
	ws.Handle("DELETE /tokens/{id}", access.Owner, a.revokeWorkspaceToken)
}

type loginBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (loginBody) Validate() httpx.FieldErrors { return nil }

// enterSignIn admits a sign-in request before its body is read.
func (a Routes) enterSignIn(w http.ResponseWriter, r *http.Request) (func(), error) {
	leave, err := a.Auth.EnterSignIn(httpx.ClientIP(r.Context()))
	if err != nil {
		httpx.DropBody(w, a.Clock.Now())
	}
	return leave, err
}

// signInBody reads the body of an admitted sign-in request. One that brings no usable body before the request's deadline
// costs its address a failure, so that holding a place is not free (S0-AUTH-28).
func signInBody[T interface{ Validate() httpx.FieldErrors }](a Routes, r *http.Request) (T, error) {
	req, err := httpx.Decode[T](r)
	if err == nil {
		err = r.Context().Err()
	}
	if err != nil {
		a.Auth.ChargeSignIn(httpx.ClientIP(r.Context()))
	}
	return req, err
}

func (a Routes) login(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	leave, err := a.enterSignIn(w, r)
	if err != nil {
		return err
	}
	defer leave()
	req, err := signInBody[loginBody](a, r)
	if err != nil {
		return err
	}
	public, machine := a.Origins()
	var view Me
	_, session, token, err := a.Auth.SignIn(ctx, req.Email, req.Password, httpx.ClientIP(ctx), r.UserAgent(),
		func(ctx context.Context, tx *db.Tx, session auth.Session) error {
			u, err := users.ByID(ctx, tx, session.UserID)
			if err != nil {
				return err
			}
			view, err = ReadMe(ctx, tx, u, session, public, machine)
			if err != nil {
				return err
			}
			return access.Audit(ctx, tx, access.Entry{Actor: session.UserID, Action: "auth.login", TargetType: "session", TargetID: session.ID})
		})
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return &httpx.Error{Status: 400, Code: "invalid_credentials", Message: "invalid email or password"}
	}
	var challenge *auth.TOTPChallenge
	if errors.As(err, &challenge) {
		return httpx.JSON(w, http.StatusOK, struct {
			Required  bool   `json:"totp_required"`
			Ticket    string `json:"ticket"`
			ExpiresMS int64  `json:"expires_ms"`
		}{true, challenge.Ticket, challenge.ExpiresMS})
	}
	if err != nil {
		return err
	}
	auth.WriteCookie(w, strings.HasPrefix(public, "https://"), token, time.UnixMilli(session.ExpiresMS).Sub(a.Clock.Now()))
	return httpx.JSON(w, http.StatusOK, view)
}

func (a Routes) me(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	u, _ := access.UserFrom(ctx)
	session, _ := access.SessionFrom(ctx)
	public, machine := a.Origins()
	view, err := ReadMe(ctx, a.DB.Reader(), u, session, public, machine)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

func (a Routes) clearCookie(w http.ResponseWriter) {
	public, _ := a.Origins()
	auth.WriteCookie(w, strings.HasPrefix(public, "https://"), "", 0)
}

func (a Routes) logout(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		u, session, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		return a.Auth.Revoke(ctx, tx, u.ID, session.ID)
	}); err != nil {
		return err
	}
	a.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type revokedMeta struct {
	Revoked int64 `json:"sessions_revoked"`
}

func (a Routes) logoutAll(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		u, _, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		n, err := a.Auth.RevokeAll(ctx, tx, u.ID, "")
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Action: "auth.logout_all", TargetType: "user", TargetID: u.ID, Meta: revokedMeta{n}})
	}); err != nil {
		return err
	}
	a.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type sessionItem struct {
	ID         string `json:"id"`
	CreatedMS  int64  `json:"created_ms"`
	LastSeenMS int64  `json:"last_seen_ms"`
	IP         string `json:"ip"`
	UserAgent  string `json:"user_agent"`
	Current    bool   `json:"current"`
}

func (a Routes) sessions(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	session, _ := access.SessionFrom(ctx)
	active, err := auth.ActiveSessions(ctx, a.DB.Reader(), session.UserID, a.Clock.Now())
	if err != nil {
		return err
	}
	items := make([]sessionItem, 0, len(active))
	for _, s := range active {
		items = append(items, sessionItem{ID: s.ID, CreatedMS: s.CreatedMS, LastSeenMS: s.LastSeenMS, IP: s.IP, UserAgent: s.UserAgent, Current: s.ID == session.ID})
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Items []sessionItem `json:"items"`
	}{items})
}

func (a Routes) revoke(w http.ResponseWriter, r *http.Request) error {
	ctx, id := r.Context(), r.PathValue("id")
	var current bool
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		u, session, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		if err := a.Auth.Revoke(ctx, tx, u.ID, id); err != nil {
			return err
		}
		current = id == session.ID
		return access.Audit(ctx, tx, access.Entry{Action: "session.revoke", TargetType: "session", TargetID: id})
	}); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return &httpx.Error{Status: 404, Code: "not_found", Message: "not found"}
		}
		return err
	}
	if current {
		a.clearCookie(w)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type confirmBody struct {
	Password string `json:"password"`
	Action   string `json:"action"`
	Target   string `json:"target"`
	Code     string `json:"code"`
	allowed  func(string) bool
}

func (req *confirmBody) Validate() httpx.FieldErrors {
	fields := make(httpx.FieldErrors)
	if len(req.Target) == 0 || len(req.Target) > 128 {
		fields["target"] = httpx.FieldError{Code: "invalid", Message: "target must have 1 to 128 bytes"}
	}
	if !req.allowed(req.Action) {
		fields["action"] = httpx.FieldError{Code: "not_allowed", Message: "action does not accept confirmation"}
	}
	return fields
}

func invalidPassword() *httpx.Error {
	return &httpx.Error{Status: 403, Code: "password_invalid", Message: "invalid password"}
}

func (a Routes) confirm(w http.ResponseWriter, r *http.Request) error {
	req := confirmBody{allowed: a.Access.NeedsConfirm}
	if err := httpx.DecodeInto(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	u, _ := access.UserFrom(ctx)
	session, _ := access.SessionFrom(ctx)
	needsCode := a.Access.NeedsCode(req.Action)
	if needsCode && u.TOTP() && req.Code == "" {
		return codeRequired()
	}
	var token string
	var expires int64
	valid, err := a.Auth.VerifyCurrent(ctx, session, httpx.ClientIP(ctx), req.Password, u.PasswordHash, func() error {
		return a.DB.Write(ctx, func(tx *db.Tx) error {
			current, _, err := access.RequireSession(ctx, tx)
			if err != nil {
				return err
			}
			if !auth.SamePasswordHash(current.PasswordHash, u.PasswordHash) {
				return invalidPassword()
			}
			if needsCode {
				if err := a.checkCode(ctx, tx, current, req.Code); err != nil {
					return err
				}
			}
			tx.AfterCommit(func() {
				token, expires = a.Auth.IssueConfirm(auth.Confirmation{
					SessionID: session.ID, UserID: u.ID, Action: req.Action, Target: req.Target, TOTPSince: current.TOTPSince,
				})
			})
			return nil
		})
	})
	if err != nil {
		return err
	}
	if !valid {
		return invalidPassword()
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Token  string `json:"confirm_token"`
		Expiry int64  `json:"expires_ms"`
	}{token, expires})
}
