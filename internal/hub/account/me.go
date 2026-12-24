// Package account serves account, sign-in and session routes.
package account

import (
	"context"

	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// SelfUser is the account profile returned to its owner.
type SelfUser struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	TZ      string `json:"tz"`
	Lang    string `json:"lang"`
	IsAdmin bool   `json:"is_admin"`
	Created int64  `json:"created"`
	// TOTP is whether two-factor sign-in is on (S18-ENR-5).
	TOTP bool `json:"totp"`
	// Nav is the user's sidebar menu (S0-NAV-1).
	Nav users.Nav `json:"nav"`
}

func selfUser(u users.User) SelfUser {
	return SelfUser{
		ID: u.ID, Email: u.Email, Name: u.Name, TZ: u.TZ, Lang: u.Lang, IsAdmin: u.IsAdmin, Created: u.Created,
		TOTP: u.TOTP(), Nav: u.Nav.Lists(),
	}
}

type workspaceRef struct {
	ID     string            `json:"id"`
	Slug   string            `json:"slug"`
	Name   string            `json:"name"`
	Status workspaces.Status `json:"status"`
	// TOTPRequired: the workspace refuses callers without two-factor sign-in (S18-WS-3).
	TOTPRequired bool `json:"totp_required"`
}

type memberView struct {
	Workspace workspaceRef `json:"workspace"`
	Role      string       `json:"role"`
	// Permissions are the effective keys, so the SPA hides what the user cannot do (S6-PERM-3).
	Permissions []string `json:"permissions"`
}

type sessionRef struct {
	ID            string `json:"id"`
	ExpiresMS     int64  `json:"expires_ms"`
	IdleExpiresMS int64  `json:"idle_expires_ms"`
}

type thresholds struct {
	SSLWarnD    int `json:"ssl_warn_d"`
	SSLCritD    int `json:"ssl_crit_d"`
	DomainWarnD int `json:"domain_warn_d"`
	DomainCritD int `json:"domain_crit_d"`
}

// Me is the authenticated caller's profile, memberships and hub URLs.
type Me struct {
	User        SelfUser     `json:"user"`
	Memberships []memberView `json:"memberships"`
	PublicURL   string       `json:"public_url"`
	MachineURL  string       `json:"machine_url"`
	Thresholds  thresholds   `json:"thresholds"`
	Session     sessionRef   `json:"session"`
}

// ReadMe loads the current memberships and settings from the supplied snapshot.
func ReadMe(ctx context.Context, q db.Querier, user users.User, session auth.Session, public, machine string) (Me, error) {
	memberships, err := workspaces.Memberships(ctx, q, user.ID)
	if err != nil {
		return Me{}, err
	}
	values, err := settings.Get(ctx, q)
	if err != nil {
		return Me{}, err
	}
	out := Me{
		User: selfUser(user), PublicURL: public, MachineURL: machine,
		Memberships: make([]memberView, 0, len(memberships)),
		Thresholds:  thresholds{values.SSLWarnD, values.SSLCritD, values.DomainWarnD, values.DomainCritD},
		Session:     sessionRef{session.ID, session.ExpiresMS, session.IdleExpiresMS},
	}
	for _, m := range memberships {
		out.Memberships = append(out.Memberships, memberView{
			Workspace: workspaceRef{ID: m.ID, Slug: m.Slug, Name: m.Name, Status: m.Status, TOTPRequired: m.TOTPRequired}, Role: m.Role, Permissions: m.Permissions,
		})
	}
	return out, nil
}
