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
			var fault *access.Fault
			if errors.As(err, &fault) {
				return req, cleanup, fault
			}
			if errors.As(err, &response) {
				return req, cleanup, response
			}
			return req, cleanup, unauthenticated()
		}
		return resolved, cleanup, nil
	}
	req = withoutHeader(req, "Authorization")
	if entry.shared {
		req = withoutHeader(req, "Cookie") // the answer is one for everybody, so nobody's session is looked up
	}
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
	}
	return req, nil, access.Evaluate(policy, identity, workspace, entry.workspace, unsafe(req.Method))
}

func withoutHeader(req *http.Request, key string) *http.Request {
	if len(req.Header.Values(key)) == 0 {
		return req
	}
	cp := req.Clone(req.Context())
	cp.Header.Del(key)
	return cp
}
