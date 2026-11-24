package httpx

import (
	"errors"
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/access"
)

func (r *Router) authorize(req *http.Request, entry *route) (*http.Request, func(), error) {
	policy := entry.policy
	if kind := policy.MachineKind(); kind != "" {
		if r.deps.AuthenticateMachine == nil {
			return req, nil, unauthenticated()
		}
		req = withoutHeader(req, "Cookie")
		resolved, cleanup, err := r.deps.AuthenticateMachine(req, kind)
		if err != nil {
			// Explicit API errors carry policy-specific responses (for example, disabled metrics).
			var response *Error
			if errors.As(err, &response) {
				return req, cleanup, response
			}
			return req, cleanup, unauthenticated()
		}
		return resolved, cleanup, nil
	}
	req = withoutHeader(req, "Authorization")
	var identity Identity
	if r.deps.Authenticate != nil {
		var err error
		req, identity, err = r.deps.Authenticate(req)
		if err != nil {
			return req, nil, err
		}
	}
	if !identity.SignedIn && (policy != access.Public || entry.workspace) {
		return req, nil, unauthenticated()
	}
	var workspace WorkspaceAccess
	if entry.workspace {
		if r.deps.ResolveWorkspace == nil {
			return req, nil, notFound()
		}
		var err error
		req, workspace, err = r.deps.ResolveWorkspace(req, req.PathValue("ws"))
		if err != nil {
			return req, nil, err
		}
		if !workspace.Found || !identity.Admin && (!workspace.Member || workspace.Status == "deleted") {
			return req, nil, notFound()
		}
	}
	if err := enforcePolicy(policy, identity, workspace); err != nil {
		return req, nil, err
	}
	if entry.workspace && unsafe(req.Method) {
		if workspace.Status == "deleted" {
			return req, nil, &Error{Status: 409, Code: "workspace_deleted", Message: "workspace is deleted"}
		}
		if workspace.Status == "suspended" && !identity.Admin {
			return req, nil, &Error{Status: 409, Code: "workspace_suspended", Message: "workspace is suspended"}
		}
	}
	return req, nil, nil
}

func enforcePolicy(policy access.Policy, identity Identity, ws WorkspaceAccess) error {
	switch policy {
	case access.Public, access.Session:
		return nil
	case access.Admin:
		if identity.Admin {
			return nil
		}
	case access.MemberOrAdmin:
		if ws.Member || identity.Admin {
			return nil
		}
	case access.DeveloperOrAdmin:
		if ws.Developer || identity.Admin {
			return nil
		}
	case access.Member, access.Developer:
		if !ws.Member {
			return &Error{Status: 403, Code: "not_member", Message: "workspace membership required"}
		}
		if policy == access.Member || ws.Developer {
			return nil
		}
	}
	return &Error{Status: 403, Code: "forbidden", Message: "access denied"}
}

func withoutHeader(req *http.Request, key string) *http.Request {
	if len(req.Header.Values(key)) == 0 {
		return req
	}
	cp := req.Clone(req.Context())
	cp.Header.Del(key)
	return cp
}
