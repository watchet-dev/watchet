package httpx

import (
	"errors"
	"net/http"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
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
	secret := apiToken(req)
	if !entry.TokenOnly {
		req = withoutHeader(req, "Authorization")
	} else if secret == "" {
		return req, nil, unauthenticated()
	}
	if secret != "" && policy != access.Public {
		return r.authorizeToken(req, entry, secret)
	}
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
	return r.evaluate(req, entry, identity)
}

func (r *Router) evaluate(req *http.Request, entry *route, identity Identity) (*http.Request, func(), error) {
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
	return req, nil, access.Evaluate(entry.policy, identity, workspace, entry.workspace, unsafe(req.Method))
}

// apiToken returns the API token a request carries as a bearer credential, "" without one.
func apiToken(req *http.Request) string {
	scheme, credential, _ := strings.Cut(req.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || !strings.HasPrefix(credential, auth.APITokenPrefix) {
		return ""
	}
	return credential
}

// authorizeToken lets an API token into an open route (S26-ACC-1, S26-ACC-2). A cookie sent along counts for nothing.
func (r *Router) authorizeToken(req *http.Request, entry *route, secret string) (*http.Request, func(), error) {
	req = withoutHeader(req, "Cookie")
	if r.deps.AuthenticateToken == nil {
		return req, nil, unauthenticated()
	}
	req, identity, err := r.deps.AuthenticateToken(req, secret)
	var limited auth.RateLimited
	if errors.As(err, &limited) {
		return req, nil, &Error{Status: 429, Code: "rate_limited", Message: "too many requests with this API token", RetryAfter: limited.RetryAfter}
	}
	if err != nil {
		return req, nil, err
	}
	if entry.Doc == nil && !entry.TokenOnly {
		return req, nil, &Error{Status: 403, Code: "token_not_allowed", Message: "this route is not open to API tokens"}
	}
	req, cleanup, err := r.evaluate(req, entry, identity)
	if err == nil && identity.NoDelete && req.Method == http.MethodDelete {
		err = access.ErrNoDelete
	}
	return req, cleanup, err
}

func withoutHeader(req *http.Request, key string) *http.Request {
	if len(req.Header.Values(key)) == 0 {
		return req
	}
	cp := req.Clone(req.Context())
	cp.Header.Del(key)
	return cp
}
