package account

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

// tokenDays are the lifetimes offered for an API token; none of them, a token never expires (S26-TOK-4).
var tokenDays = []int{30, 90, 365}

// Token is an API token as its owner and the owner of its workspace see it. The secret is in no answer but the one to
// its creation.
type Token struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	User       TokenUser      `json:"user"`
	Workspace  TokenWorkspace `json:"workspace"`
	Keys       []string       `json:"permissions"`
	CanDelete  bool           `json:"can_delete"`
	CreatedMS  int64          `json:"created_ms"`
	ExpiresMS  *int64         `json:"expires_ms"`
	LastUsedMS *int64         `json:"last_used_ms"`
}

type TokenUser struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type TokenWorkspace struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type tokenList struct {
	Items []Token `json:"items"`
}

func listTokens(ctx context.Context, q db.Querier, userID, workspaceID string) (tokenList, error) {
	rows, err := auth.ListAPITokens(ctx, q, userID, workspaceID)
	list := tokenList{Items: make([]Token, 0, len(rows))}
	for _, t := range rows {
		list.Items = append(list.Items, Token{
			ID: t.ID, Name: t.Name, User: TokenUser{t.UserID, t.UserName, t.UserEmail},
			Workspace: TokenWorkspace{t.WorkspaceID, t.WorkspaceSlug, t.WorkspaceName},
			Keys:      t.Permissions, CanDelete: t.CanDelete, CreatedMS: t.CreatedMS, ExpiresMS: t.ExpiresMS, LastUsedMS: t.LastUsedMS,
		})
	}
	return list, err
}

func (a Routes) tokens(w http.ResponseWriter, r *http.Request) error {
	u, _ := access.UserFrom(r.Context())
	list, err := listTokens(r.Context(), a.DB.Reader(), u.ID, "")
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, list)
}

type tokenBody struct {
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	CanDelete   bool     `json:"can_delete"`
	// ExpiresDays is one of tokenDays, null for a token that never expires.
	ExpiresDays *int `json:"expires_days"`
}

func (req tokenBody) Validate() httpx.FieldErrors {
	fields := make(httpx.FieldErrors)
	fields.Add("name", httpx.NameError(req.Name))
	if req.ExpiresDays != nil && !slices.Contains(tokenDays, *req.ExpiresDays) {
		fields["expires_days"] = httpx.FieldError{Code: "invalid", Message: "expected 30, 90, 365 or null"}
	}
	return fields
}

type tokenMeta struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	CanDelete   bool     `json:"can_delete"`
	ExpiresMS   *int64   `json:"expires_ms"`
}

// createToken makes an API token of the signed-in user for one workspace and shows its secret this once (S26-TOK-1).
func (a Routes) createToken(w http.ResponseWriter, r *http.Request) error {
	req, err := httpx.Decode[tokenBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	u, _ := access.UserFrom(ctx)
	var lifetime time.Duration
	if req.ExpiresDays != nil {
		lifetime = time.Duration(*req.ExpiresDays) * 24 * time.Hour
	}
	var out struct {
		Secret string `json:"secret"`
		Token  Token  `json:"token"`
	}
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, "token.create", req.WorkspaceID); err != nil {
			return err
		}
		member, err := workspaces.MemberByID(ctx, tx, req.WorkspaceID, u.ID)
		if err != nil {
			return err
		}
		keys, known := workspaces.NormalizePermissions(req.Permissions)
		if !known || slices.ContainsFunc(keys, func(k string) bool {
			return !slices.Contains(workspaces.TokenPermissions, k) || !member.Can(k)
		}) {
			return &httpx.Error{Status: 400, Code: "validation", Message: "invalid fields", Fields: httpx.FieldErrors{
				"permissions": {Code: "not_allowed", Message: "a token carries only permissions of its owner that tokens can use"},
			}}
		}
		if err := a.Access.RequireConfirm(ctx, tx, "token.create", req.WorkspaceID); err != nil {
			return err
		}
		token, secret, err := a.Auth.NewAPIToken(ctx, tx, auth.APIToken{
			WorkspaceID: req.WorkspaceID, UserID: u.ID, Name: strings.TrimSpace(req.Name), Permissions: keys, CanDelete: req.CanDelete,
		}, lifetime)
		if errors.Is(err, auth.ErrAPITokenLimit) {
			return &httpx.Error{Status: 409, Code: "token_limit", Message: "a member has at most 5 API tokens in a workspace"}
		}
		if err != nil {
			return err
		}
		list, err := listTokens(ctx, tx, u.ID, req.WorkspaceID)
		if err != nil {
			return err
		}
		out.Secret = secret
		out.Token = list.Items[slices.IndexFunc(list.Items, func(t Token) bool { return t.ID == token.ID })]
		return access.Audit(ctx, tx, access.Entry{
			Action: "token.create", WorkspaceID: &req.WorkspaceID, TargetType: "api_token", TargetID: token.ID,
			Meta: tokenMeta{token.Name, keys, token.CanDelete, token.ExpiresMS},
		})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, out)
}

func (a Routes) revokeToken(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	return deleteToken(w, a.DB.Write(ctx, func(tx *db.Tx) error {
		u, _, err := access.RequireSession(ctx, tx)
		if err != nil {
			return err
		}
		return dropToken(ctx, tx, r.PathValue("id"), u.ID, "")
	}))
}

// workspaceTokens shows the owner of a workspace the tokens of all its members (S26-OWN-1).
func (a Routes) workspaceTokens(w http.ResponseWriter, r *http.Request) error {
	ws, _, _ := access.WorkspaceFrom(r.Context())
	list, err := listTokens(r.Context(), a.DB.Reader(), "", ws.ID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, list)
}

func (a Routes) revokeWorkspaceToken(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ws, _, _ := access.WorkspaceFrom(ctx)
	return deleteToken(w, a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, "token.revoke", ws.ID); err != nil {
			return err
		}
		return dropToken(ctx, tx, r.PathValue("id"), "", ws.ID)
	}))
}

func dropToken(ctx context.Context, tx *db.Tx, id, userID, workspaceID string) error {
	token, err := auth.DeleteAPIToken(ctx, tx, id, userID, workspaceID)
	if err != nil {
		return err
	}
	return access.Audit(ctx, tx, access.Entry{
		Action: "token.revoke", WorkspaceID: &token.WorkspaceID, TargetType: "api_token", TargetID: token.ID,
		Meta: tokenMeta{token.Name, token.Permissions, token.CanDelete, token.ExpiresMS},
	})
}

func deleteToken(w http.ResponseWriter, err error) error {
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: 404, Code: "not_found", Message: "not found"}
	}
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}
