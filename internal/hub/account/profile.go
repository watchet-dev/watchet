package account

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

type updateBody struct {
	Name *string    `json:"name"`
	TZ   *string    `json:"tz"`
	Lang *string    `json:"lang"`
	Nav  *users.Nav `json:"nav"`
}

func (req updateBody) Validate() httpx.FieldErrors {
	fields := make(httpx.FieldErrors)
	if req.Name != nil {
		fields.Add("name", httpx.NameError(*req.Name))
	}
	if req.TZ != nil {
		fields.Add("tz", httpx.TimeZoneError(*req.TZ))
	}
	if req.Lang != nil {
		fields.Add("lang", httpx.LanguageError(*req.Lang))
	}
	if req.Nav != nil {
		fields.Add("nav", navError(*req.Nav))
	}
	return fields
}

func (a Routes) update(w http.ResponseWriter, r *http.Request) error {
	req, err := httpx.Decode[updateBody](r)
	if err != nil {
		return err
	}
	if req.Name == nil && req.TZ == nil && req.Lang == nil && req.Nav == nil {
		return &httpx.Error{Status: 400, Code: "bad_request", Message: "expected at least one account field"}
	}
	ctx := r.Context()
	var view SelfUser
	if err := a.DB.Write(ctx, func(tx *db.Tx) error {
		u, _, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		if req.Nav != nil {
			u.Nav = *req.Nav
			if err := users.SetNav(ctx, tx, u.ID, u.Nav); err != nil {
				return err
			}
		}
		fields := make([]string, 0, 3)
		if req.Name != nil {
			u.Name = strings.TrimSpace(*req.Name)
			fields = append(fields, "name")
		}
		if req.TZ != nil {
			u.TZ = *req.TZ
			fields = append(fields, "tz")
		}
		if req.Lang != nil {
			u.Lang = *req.Lang
			fields = append(fields, "lang")
		}
		view = selfUser(u)
		if len(fields) == 0 {
			return nil // only the menu, which the audit log leaves out (S0-NAV-1)
		}
		if err := users.SetProfile(ctx, tx, u.ID, u.Name, u.TZ, u.Lang); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Action: "account.update", TargetType: "user", TargetID: u.ID, Meta: struct {
			Fields []string `json:"fields"`
		}{fields}})
	}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

type passwordBody struct {
	Current string `json:"current"`
	New     string `json:"new"`
	// Code is the authenticator code a user with two-factor sign-in on also gives (S18-CNF-2).
	Code string `json:"code"`
}

func (req passwordBody) Validate() httpx.FieldErrors {
	fields := make(httpx.FieldErrors)
	fields.Add("new", httpx.PasswordError(req.New))
	if subtle.ConstantTimeCompare([]byte(req.New), []byte(req.Current)) == 1 {
		fields["new"] = httpx.FieldError{Code: "invalid", Message: "new password must differ from current password"}
	}
	return fields
}

func (a Routes) password(w http.ResponseWriter, r *http.Request) error {
	req, err := httpx.Decode[passwordBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	u, _ := access.UserFrom(ctx)
	session, _ := access.SessionFrom(ctx)
	if u.TOTP() && req.Code == "" {
		return codeRequired()
	}
	valid, err := a.Auth.VerifyCurrent(ctx, session, httpx.ClientIP(ctx), req.Current, u.PasswordHash, func() error {
		return a.changePassword(r, u, req.New, req.Code)
	})
	if err != nil {
		return err
	}
	if !valid {
		return invalidPassword()
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// changePassword stores the new password and signs out the user's other sessions, unless the password changed
// since the current one was verified.
func (a Routes) changePassword(r *http.Request, u users.User, password, code string) error {
	ctx := r.Context()
	hash, err := a.Auth.HashPassword(ctx, password)
	if err != nil {
		return err
	}
	return a.DB.Write(ctx, func(tx *db.Tx) error {
		current, active, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		if !auth.SamePasswordHash(current.PasswordHash, u.PasswordHash) {
			return invalidPassword()
		}
		if err := a.checkCode(ctx, tx, current, code); err != nil {
			return err
		}
		if err := users.SetPassword(ctx, tx, current.ID, hash); err != nil {
			return err
		}
		n, err := a.Auth.RevokeAll(ctx, tx, current.ID, active.ID)
		if err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{Action: "account.password_change", TargetType: "user", TargetID: current.ID, Meta: revokedMeta{n}})
	})
}
