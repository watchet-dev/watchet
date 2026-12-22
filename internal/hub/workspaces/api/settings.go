package api

import (
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type settingsBody struct {
	TOTPRequired *bool `json:"totp_required"`
}

func (b settingsBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	if b.TOTPRequired == nil {
		f["totp_required"] = httpx.FieldError{Code: "required", Message: "expected true or false"}
	}
	return f
}

type settingsView struct {
	TOTPRequired bool `json:"totp_required"`
}

// patchSettings sets the owner's workspace settings: whether members need two-factor sign-in, which only a
// confirmed request turns off (S18-WS-1).
func (a *Routes) patchSettings(w http.ResponseWriter, r *http.Request) error {
	body, err := httpx.Decode[settingsBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	required := *body.TOTPRequired
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, "workspace.settings", ws.ID); err != nil {
			return err
		}
		user, _, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		if required && !user.TOTP() {
			// The owner would lock themselves out of the setting that turns it off.
			return fault(409, "totp_not_enabled", "turn on two-factor sign-in for your own account first")
		}
		current, err := workspaces.ByID(ctx, tx, ws.ID)
		if err != nil || current.TOTPRequired == required {
			return found(err)
		}
		if !required {
			if err := a.Access.RequireConfirm(ctx, tx, "workspace.totp_off", ws.ID); err != nil {
				return err
			}
		}
		if err := workspaces.SetTOTPRequired(ctx, tx, ws.ID, required); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "workspace.totp_required", WorkspaceID: &ws.ID, TargetType: "workspace", TargetID: ws.ID,
			Meta: struct {
				Required bool `json:"required"`
			}{required},
		})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, settingsView{required})
}
