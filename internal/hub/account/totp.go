package account

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

// Two-factor sign-in routes (Stage 18).

func codeRequired() *httpx.Error {
	return &httpx.Error{Status: 403, Code: "totp_code_required", Message: "two-factor code required"}
}

func totpEnabled() *httpx.Error {
	return &httpx.Error{Status: 409, Code: "totp_enabled", Message: "two-factor sign-in is already on"}
}

func totpDisabled() *httpx.Error {
	return &httpx.Error{Status: 409, Code: "totp_not_enabled", Message: "two-factor sign-in is off"}
}

// codeError maps a refused code; status is 400 where the code is the request's subject, 403 in a confirmation.
func codeError(err error, status int) error {
	switch {
	case errors.Is(err, auth.ErrCodeInvalid):
		return &httpx.Error{Status: status, Code: "totp_code_invalid", Message: "invalid two-factor code"}
	case errors.Is(err, auth.ErrTOTPDisabled):
		return totpDisabled()
	}
	return err
}

// checkCode spends the authenticator code when the current user has two-factor sign-in on (S18-CNF-1).
func (a Routes) checkCode(ctx context.Context, tx *db.Tx, current users.User, code string) error {
	if !current.TOTP() {
		return nil
	}
	if code == "" {
		return codeRequired()
	}
	return codeError(a.Auth.CheckCode(ctx, tx, current.ID, code, false), 403)
}

type loginCodeBody struct {
	Ticket string `json:"ticket"`
	Code   string `json:"code"`
}

func (loginCodeBody) Validate() httpx.FieldErrors { return nil }

func (a Routes) loginCode(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	leave, err := a.enterSignIn(w, r)
	if err != nil {
		return err
	}
	defer leave()
	req, err := signInBody[loginCodeBody](a, r)
	if err != nil {
		return err
	}
	public, machine := a.Origins()
	var view Me
	_, session, token, err := a.Auth.SignInCode(ctx, req.Ticket, req.Code, httpx.ClientIP(ctx), r.UserAgent(),
		func(ctx context.Context, tx *db.Tx, session auth.Session, factor auth.SecondFactor) error {
			u, err := users.ByID(ctx, tx, session.UserID)
			if err != nil {
				return err
			}
			view, err = ReadMe(ctx, tx, u, session, public, machine)
			if err != nil {
				return err
			}
			return access.Audit(ctx, tx, access.Entry{
				Actor: session.UserID, Action: "auth.login", TargetType: "session", TargetID: session.ID, Meta: factor,
			})
		})
	if errors.Is(err, auth.ErrTicketInvalid) {
		// No sign-in limiter saw this attempt, and a made-up ticket must not hold a place for free.
		a.Auth.ChargeSignIn(httpx.ClientIP(ctx))
		return &httpx.Error{Status: 400, Code: "totp_ticket_invalid", Message: "sign-in expired, enter the password again"}
	}
	if err != nil {
		return codeError(err, 400)
	}
	auth.WriteCookie(w, strings.HasPrefix(public, "https://"), token, time.UnixMilli(session.ExpiresMS).Sub(a.Clock.Now()))
	return httpx.JSON(w, http.StatusOK, view)
}

type totpStatus struct {
	Enabled  bool   `json:"enabled"`
	SinceMS  *int64 `json:"since_ms"`
	CodesOut int    `json:"recovery_codes_left"`
}

func (a Routes) totpStatus(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	session, _ := access.SessionFrom(ctx)
	u, err := users.ByID(ctx, a.DB.Reader(), session.UserID)
	if err != nil {
		return err
	}
	out := totpStatus{Enabled: u.TOTP()}
	if out.Enabled {
		out.SinceMS = &u.TOTPSince
		if out.CodesOut, err = auth.RecoveryCodesLeft(ctx, a.DB.Reader(), u.ID); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, out)
}

type passwordOnly struct {
	Password string `json:"password"`
}

func (passwordOnly) Validate() httpx.FieldErrors { return nil }

// verified runs then in a write after the caller's password is checked under the confirmation limits, as the
// password change does; a password changed meanwhile is refused.
func (a Routes) verified(r *http.Request, password string, then func(*db.Tx, users.User, auth.Session) error) error {
	ctx := r.Context()
	u, _ := access.UserFrom(ctx)
	session, _ := access.SessionFrom(ctx)
	valid, err := a.Auth.VerifyCurrent(ctx, session, httpx.ClientIP(ctx), password, u.PasswordHash, func() error {
		return a.DB.Write(ctx, func(tx *db.Tx) error {
			current, active, err := access.RequireSession(ctx, tx)
			if err != nil {
				return err
			}
			if !auth.SamePasswordHash(current.PasswordHash, u.PasswordHash) {
				return invalidPassword()
			}
			return then(tx, current, active)
		})
	})
	if err != nil {
		return err
	}
	if !valid {
		return invalidPassword()
	}
	return nil
}

type totpSetup struct {
	Secret    string `json:"secret"`
	URI       string `json:"uri"`
	QR        string `json:"qr"`
	ExpiresMS int64  `json:"expires_ms"`
}

func (a Routes) totpSetup(w http.ResponseWriter, r *http.Request) error {
	req, err := httpx.Decode[passwordOnly](r)
	if err != nil {
		return err
	}
	if u, _ := access.UserFrom(r.Context()); u.TOTP() {
		return totpEnabled()
	}
	var secret []byte
	var out totpSetup
	if err := a.verified(r, req.Password, func(tx *db.Tx, current users.User, session auth.Session) error {
		if current.TOTP() {
			return totpEnabled()
		}
		tx.AfterCommit(func() { secret, out.ExpiresMS = a.Auth.BeginTOTP(session) })
		return nil
	}); err != nil {
		return err
	}
	u, _ := access.UserFrom(r.Context())
	out.Secret, out.URI = auth.EncodeTOTPSecret(secret), auth.TOTPURI(u.Email, secret)
	code, err := qr.Encode(out.URI, qr.M)
	if err != nil {
		return err
	}
	code.Scale = 6
	out.QR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
	return httpx.JSON(w, http.StatusOK, out)
}

type enableBody struct {
	Code string `json:"code"`
}

func (enableBody) Validate() httpx.FieldErrors { return nil }

type recoveryCodes struct {
	Codes []string `json:"recovery_codes"`
}

func (a Routes) totpEnable(w http.ResponseWriter, r *http.Request) error {
	req, err := httpx.Decode[enableBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var codes []string
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		current, session, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		if current.TOTP() {
			return totpEnabled()
		}
		var n int64
		codes, n, err = a.Auth.EnableTOTP(ctx, tx, session, req.Code)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Action: "account.totp_enable", TargetType: "user", TargetID: current.ID, Meta: revokedMeta{n}})
	})
	switch {
	case errors.Is(err, auth.ErrSetupExpired):
		return &httpx.Error{Status: 409, Code: "totp_setup_expired", Message: "two-factor setup expired, start again"}
	case errors.Is(err, auth.ErrTOTPEnabled):
		return totpEnabled()
	case err != nil:
		return codeError(err, 400)
	}
	return httpx.JSON(w, http.StatusOK, recoveryCodes{codes})
}

type passwordAndCode struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (passwordAndCode) Validate() httpx.FieldErrors { return nil }

// withCode decodes a password and an authenticator code for a change to the caller's own second factor and
// refuses it before the password is checked when TOTP is off or the code is missing.
func withCode(r *http.Request) (passwordAndCode, error) {
	req, err := httpx.Decode[passwordAndCode](r)
	if err != nil {
		return req, err
	}
	if u, _ := access.UserFrom(r.Context()); !u.TOTP() {
		return req, totpDisabled()
	}
	if req.Code == "" {
		return req, codeRequired()
	}
	return req, nil
}

func (a Routes) totpDisable(w http.ResponseWriter, r *http.Request) error {
	req, err := withCode(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if err := a.verified(r, req.Password, func(tx *db.Tx, current users.User, session auth.Session) error {
		if !current.TOTP() {
			return totpDisabled()
		}
		// A recovery code also counts here, so a lost phone does not need an admin (owner, 2026-12-21).
		if err := codeError(a.Auth.CheckCode(ctx, tx, current.ID, req.Code, true), 403); err != nil {
			return err
		}
		_, n, err := a.Auth.DisableTOTP(ctx, tx, current.ID, session.ID)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Action: "account.totp_disable", TargetType: "user", TargetID: current.ID, Meta: revokedMeta{n}})
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a Routes) totpRecoveryCodes(w http.ResponseWriter, r *http.Request) error {
	req, err := withCode(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var codes []string
	if err := a.verified(r, req.Password, func(tx *db.Tx, current users.User, _ auth.Session) error {
		if !current.TOTP() {
			return totpDisabled()
		}
		if err := a.checkCode(ctx, tx, current, req.Code); err != nil {
			return err
		}
		var err error
		if codes, err = a.Auth.NewRecoveryCodes(ctx, tx, current.ID); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Action: "account.totp_recovery_codes", TargetType: "user", TargetID: current.ID})
	}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, recoveryCodes{codes})
}
