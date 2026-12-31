// Package httpx routes hub requests and applies the API's HTTP conventions.
package httpx

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/redact"
)

// Handler serves a route and returns any rendering or application error.
type Handler func(http.ResponseWriter, *http.Request) error

// HostClass controls which configured hosts may serve a route.
type HostClass uint8

const (
	UIHost HostClass = iota
	MachineHost
	AnyHost
)

const (
	defaultBodyLimit = 64 << 10
	// readTimeout is how long a request may take to arrive, its body included.
	readTimeout = 30 * time.Second
)

// RouteInfo describes a registered route.
type RouteInfo struct {
	Method, Pattern, Policy                    string
	HostClass                                  HostClass
	BodyLimit                                  int64
	RequestDeadline, ReadTimeout, WriteTimeout time.Duration
	ConfirmAction                              string
	// Doc describes a route that is open to API tokens, nil for every other route.
	Doc *Doc
	// TokenOnly marks a route that nothing but an API token enters, see TokenOnly.
	TokenOnly bool
}

type route struct {
	RouteInfo
	policy    access.Policy
	workspace bool
	preBody   func(*http.Request) error
	observe   func(int)
	upgrade   bool
	rawBody   bool
	shared    bool
	cors      bool
}

// RouteOption configures a route at registration.
type RouteOption func(*route)

// Hosts assigns the route's host class.
func Hosts(c HostClass) RouteOption { return func(r *route) { r.HostClass = c } }

// BodyLimit overrides the default request body size.
func BodyLimit(n int64) RouteOption { return func(r *route) { r.BodyLimit = n } }

// RawBody accepts a body of any media type while enforcing the route's size limit.
func RawBody() RouteOption { return func(r *route) { r.rawBody = true } }

// Shared lets browsers and proxies keep a successful answer for a minute: it is the same for everyone who may ask.
func Shared() RouteOption { return func(r *route) { r.shared = true } }

// CORS enables the fixed SDK CORS policy and automatic preflight for a machine route.
func CORS() RouteOption { return func(r *route) { r.cors = true } }

// LongWrite raises the write deadline for a streaming route.
func LongWrite(d time.Duration) RouteOption { return func(r *route) { r.WriteTimeout = d } }

// LongRead raises the read deadline for a streaming route.
func LongRead(d time.Duration) RouteOption { return func(r *route) { r.ReadTimeout = d } }

// Deadline overrides the default API request deadline for a route.
func Deadline(d time.Duration) RouteOption { return func(r *route) { r.RequestDeadline = d } }

// PreBody runs a request check before media type and body size validation.
func PreBody(check func(*http.Request) error) RouteOption {
	return func(r *route) { r.preBody = check }
}

// ObserveStatus reports a matched route's final result, including early refusals.
func ObserveStatus(observe func(int)) RouteOption {
	return func(r *route) { r.observe = observe }
}

// Upgrade removes HTTP connection deadlines for a machine protocol upgrade.
func Upgrade() RouteOption { return func(r *route) { r.upgrade = true } }

// Doc describes an open route in the API reference (S26-DOC-1): what it does and its query parameters. The types of its
// body and its answer are recorded from real calls, see RecordShapes.
type Doc struct {
	Summary string
	Query   []string
	// Fields returns the names a body may set when it is decoded into a map, see Takes; nil for other bodies.
	Fields func() []string
}

// Open lets API tokens call the route and puts it into the API reference. The route's shape is then a promise to
// people's scripts: see docs/api.md.
func Open(summary string, query ...string) RouteOption {
	return func(r *route) { r.Doc = &Doc{Summary: summary, Query: query} }
}

// Takes names the fields of an open route's body for the API reference, where the body is a map and not a struct: those the
// code that checks the body knows, and more ones the route takes out before.
func Takes(known func() []string, more ...string) RouteOption {
	return func(r *route) { r.Doc.Fields = func() []string { return append(known(), more...) } }
}

// TokenOnly makes a route that takes an API token and no session. Its handler gets the Authorization header, which it needs
// to call open routes for the token's owner.
func TokenOnly() RouteOption { return func(r *route) { r.TokenOnly = true } }

// Confirm records the action whose confirmation a write handler verifies.
func Confirm(action string) RouteOption { return func(r *route) { r.ConfirmAction = action } }

// Identity describes the browser principal for policy evaluation.
type Identity = access.Identity

// WorkspaceAccess describes the authenticated caller's access to a resolved workspace.
type WorkspaceAccess = access.WorkspaceAccess

// RouterDeps supplies the clock, configuration and authorization callbacks.
type RouterDeps struct {
	Clock          clock.Clock
	Log            *slog.Logger
	Origins        func() (public, machine string)
	TrustedProxies []netip.Prefix

	Authenticate        func(*http.Request) (*http.Request, Identity, error)
	AuthenticateToken   func(*http.Request, string) (*http.Request, Identity, error)
	AuthenticateMachine func(*http.Request, string) (*http.Request, func(), error)
	ResolveWorkspace    func(*http.Request, string) (*http.Request, WorkspaceAccess, error)
}

// Router owns registration and dispatch.
type Router struct {
	deps                RouterDeps
	mux, api, downloads *http.ServeMux
	crossOrigin         http.CrossOriginProtection
	frozen              bool
	routes              []RouteInfo
	byPattern           map[string]*route
	shapes              ShapeRecorder
	responses           [4]atomic.Uint64
}

// NewRouter creates a router with registration open.
func NewRouter(d RouterDeps) *Router {
	if d.Clock == nil {
		d.Clock = clock.Real()
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	d.TrustedProxies = slices.Clone(d.TrustedProxies)
	return &Router{deps: d, mux: http.NewServeMux(), api: http.NewServeMux(), downloads: http.NewServeMux(), byPattern: make(map[string]*route)}
}

// Handle registers one route with its policy.
func (r *Router) Handle(pattern string, p access.Policy, h Handler, opts ...RouteOption) {
	r.handle(pattern, p, h, false, opts)
}

func (r *Router) handle(pattern string, p access.Policy, h Handler, workspace bool, opts []RouteOption) {
	if r.frozen {
		panic(errors.New("route registry is frozen"))
	}
	if p.Name() == "" {
		panic(errors.New("route policy is required"))
	}
	method, path, ok := strings.Cut(pattern, " ")
	if !ok || method == "" || !strings.HasPrefix(path, "/") || method == http.MethodOptions || h == nil {
		panic(errors.New("route requires a supported method, absolute path and handler"))
	}
	entry := &route{RouteInfo: RouteInfo{Method: method, Pattern: pattern, Policy: p.Name(), BodyLimit: defaultBodyLimit}, policy: p, workspace: workspace}
	for _, opt := range opts {
		opt(entry)
	}
	if entry.BodyLimit <= 0 {
		panic(errors.New("route body limit must be positive"))
	}
	if entry.upgrade && p.MachineKind() == "" {
		panic(errors.New("protocol upgrades require a machine policy"))
	}
	if entry.Doc != nil && (!workspace || entry.ConfirmAction != "") {
		panic(errors.New("only workspace routes without a confirmation are open to API tokens"))
	}
	if entry.cors && p.MachineKind() == "" {
		panic(errors.New("CORS requires a machine policy"))
	}
	mux := r.muxFor(path)
	mux.HandleFunc(pattern, func(w http.ResponseWriter, req *http.Request) {
		if err := r.serveRoute(w, req, entry, h); err != nil {
			r.render(w, req, err)
		}
	})
	r.routes = append(r.routes, entry.RouteInfo)
	r.byPattern[pattern] = entry
	if entry.cors {
		options := http.MethodOptions + " " + path
		mux.HandleFunc(options, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		r.byPattern[options] = entry
	}
}

func (r *Router) muxFor(path string) *http.ServeMux {
	switch {
	case strings.HasPrefix(path, "/api/"):
		return r.api
	case strings.HasPrefix(path, "/dl/"):
		return r.downloads
	default:
		return r.mux
	}
}

// Workspace prefixes routes whose workspace slug is resolved after authentication.
func (r *Router) Workspace(prefix string) *WorkspaceRouter {
	if !strings.Contains(prefix, "/{ws}") {
		panic(errors.New("workspace prefix must contain {ws}"))
	}
	return &WorkspaceRouter{router: r, prefix: strings.TrimSuffix(prefix, "/")}
}

// WorkspaceRouter registers a group of routes scoped to a workspace slug.
type WorkspaceRouter struct {
	router *Router
	prefix string
}

// Handle registers a method and a path relative to the workspace prefix.
func (w *WorkspaceRouter) Handle(pattern string, p access.Policy, h Handler, opts ...RouteOption) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok || !strings.HasPrefix(path, "/") {
		panic(errors.New("workspace route requires a method and relative path"))
	}
	w.router.handle(method+" "+w.prefix+path, p, h, true, opts)
}

// ShapeRecorder receives the Go type of a route's decoded body (in) or of its successful JSON answer.
type ShapeRecorder func(pattern string, in bool, t reflect.Type)

// RecordShapes reports the types of bodies and answers to a test that writes the API reference; the hub never sets it.
func (r *Router) RecordShapes(record ShapeRecorder) { r.shapes = record }

type shapeKey struct{}

// Routes returns every route in registration order.
func (r *Router) Routes() []RouteInfo { return slices.Clone(r.routes) }

// Freeze completes route registration.
func (r *Router) Freeze() { r.frozen = true }

// Frozen reports whether route registration has finished.
func (r *Router) Frozen() bool { return r.frozen }

type requestContext struct {
	id      string
	ip      netip.Addr
	confirm string
}

type requestKey struct{}

// ClientIP returns the client address computed from the peer and trusted proxies.
func ClientIP(ctx context.Context) netip.Addr {
	v, _ := ctx.Value(requestKey{}).(requestContext)
	return v.ip
}

// RequestID returns the generated request identifier.
func RequestID(ctx context.Context) string {
	v, _ := ctx.Value(requestKey{}).(requestContext)
	return v.id
}

// ConfirmToken returns the supplied confirmation token for transaction-level verification.
func ConfirmToken(ctx context.Context) string {
	v, _ := ctx.Value(requestKey{}).(requestContext)
	return v.confirm
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	mux := r.muxFor(req.URL.Path)
	api := mux == r.api
	started := r.deps.Clock.Now()
	public, machine := "", ""
	if r.deps.Origins != nil {
		public, machine = r.deps.Origins()
	}
	peer := peerIP(req.RemoteAddr)
	ip := forwardedIP(peer, req.Header.Values("X-Forwarded-For"), r.deps.TrustedProxies)
	id := db.NewID(r.deps.Clock)
	ctx := context.WithValue(req.Context(), requestKey{}, requestContext{id, ip, req.Header.Get("X-Watchet-Confirm")})
	ctx = access.WithRequestData(ctx, ip.String(), req.Header.Get("X-Watchet-Confirm"))
	handler, pattern := mux.Handler(req)
	entry := r.byPattern[pattern]
	if api {
		deadline := 15 * time.Second
		if entry != nil && entry.RequestDeadline > 0 {
			deadline = entry.RequestDeadline
		}
		var cancel context.CancelFunc
		ctx, cancel = clock.WithTimeout(ctx, r.deps.Clock, deadline)
		defer cancel()
	}
	req = req.WithContext(ctx)
	w.Header().Set("X-Request-Id", id)
	if api {
		apiHeaders(w.Header(), strings.HasPrefix(public, "https://"))
	}
	response := &responseWriter{
		ResponseWriter: w, head: req.Method == http.MethodHead,
		id: id, api: api, secure: strings.HasPrefix(public, "https://"),
		cors: entry != nil && entry.cors, shared: entry != nil && entry.shared,
	}
	routePattern := ""
	defer func() {
		panicValue := recover()
		panicErr, _ := panicValue.(error)
		abort := errors.Is(panicErr, http.ErrAbortHandler)
		if panicValue != nil && !abort {
			r.deps.Log.ErrorContext(ctx, "HTTP handler panicked", "stack", string(debug.Stack()), "request_id", id)
			if response.status == 0 {
				response.Header().Del("Content-Length")
				writeError(response, id, internalError())
			} else {
				abort = true
			}
		}
		if abort {
			if entry != nil && entry.observe != nil {
				entry.observe(http.StatusInternalServerError)
			}
			panic(http.ErrAbortHandler)
		}
		if response.status == 0 {
			response.WriteHeader(http.StatusOK)
		}
		if entry != nil && entry.observe != nil {
			entry.observe(response.status)
		}
		if class := response.status / 100; class >= 2 && class <= 5 {
			r.responses[class-2].Add(1)
		}
		if duration := r.deps.Clock.Now().Sub(started); response.status >= 500 || duration > time.Second {
			r.deps.Log.InfoContext(ctx, "HTTP request", "method", req.Method, "route", routePattern, "status", response.status,
				"duration_ms", duration.Milliseconds(), "request_id", id, "ip", ip.String())
		}
	}()
	ok, machineOnly := classifyHost(req.Host, public, machine, peer)
	if !ok {
		response.WriteHeader(http.StatusMisdirectedRequest)
		return
	}
	if entry == nil {
		if api || mux == r.downloads || machineOnly {
			r.unmatched(response, req, mux, handler, machineOnly)
		} else {
			handler.ServeHTTP(response, req)
		}
		return
	}
	routePattern = pattern
	if r.shapes != nil {
		response.shape = func(t reflect.Type) { r.shapes(pattern, false, t) }
		req = req.WithContext(context.WithValue(ctx, shapeKey{}, func(t reflect.Type) { r.shapes(pattern, true, t) }))
	}
	if machineOnly && entry.HostClass == UIHost {
		r.render(response, req, notFound())
		return
	}
	mux.ServeHTTP(response, req)
}

func (r *Router) unmatched(w *responseWriter, req *http.Request, mux *http.ServeMux, handler http.Handler, machineOnly bool) {
	info := &responseWriter{ResponseWriter: discardWriter{header: make(http.Header)}}
	handler.ServeHTTP(info, req)
	if info.status == http.StatusMethodNotAllowed {
		allow := info.Header().Get("Allow")
		if machineOnly {
			methods := strings.Split(allow, ", ")
			methods = slices.DeleteFunc(methods, func(method string) bool {
				candidate := *req
				candidate.Method = method
				_, pattern := mux.Handler(&candidate)
				entry := r.byPattern[pattern]
				return entry == nil || entry.HostClass == UIHost
			})
			allow = strings.Join(methods, ", ")
		}
		if allow != "" {
			w.Header().Set("Allow", allow)
			r.render(w, req, &Error{Status: 405, Code: "method_not_allowed", Message: "method not allowed"})
			return
		}
	}
	r.render(w, req, notFound())
}

func (r *Router) serveRoute(w http.ResponseWriter, req *http.Request, entry *route, h Handler) error {
	if entry.policy.MachineKind() == "" {
		if err := r.crossOrigin.Check(req); err != nil {
			return &Error{Status: 403, Code: "cross_origin", Message: "cross-origin request denied"}
		}
	}
	if entry.preBody != nil {
		if err := entry.preBody(req); err != nil {
			return err
		}
	}
	if err := limitBody(w, req, entry.BodyLimit, entry.rawBody, r.deps.Clock.Now()); err != nil {
		DropBody(w, r.deps.Clock.Now())
		return err
	}
	req, cleanup, err := r.authorize(req, entry)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return err
	}
	if entry.upgrade {
		c := http.NewResponseController(w)
		for _, err := range []error{c.SetReadDeadline(time.Time{}), c.SetWriteDeadline(time.Time{})} {
			if err != nil && !errors.Is(err, http.ErrNotSupported) {
				return err
			}
		}
	} else if entry.ReadTimeout > 0 || entry.WriteTimeout > 0 {
		c := http.NewResponseController(w)
		now := r.deps.Clock.Now()
		if entry.ReadTimeout > 0 {
			if err := c.SetReadDeadline(now.Add(entry.ReadTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				return err
			}
		}
		if entry.WriteTimeout > 0 {
			if err := c.SetWriteDeadline(now.Add(entry.WriteTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				return err
			}
		}
	}
	return h(w, req)
}

// NewServer applies the hub's HTTP limits.
func NewServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: readTimeout,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 16 << 10,
	}
}

type responseWriter struct {
	http.ResponseWriter
	shape  func(reflect.Type)
	status int
	head   bool
	id     string
	api    bool
	secure bool
	cors   bool
	shared bool
}

func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *responseWriter) FlushError() error {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *responseWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	for key := range w.Header() {
		if strings.HasPrefix(strings.ToLower(key), "access-control-") {
			delete(w.Header(), key)
		}
	}
	if w.cors {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "content-type, content-encoding, x-sentry-auth, authorization, sentry-trace, baggage")
		h.Set("Access-Control-Expose-Headers", "retry-after")
		h.Set("Access-Control-Max-Age", "86400")
	}
	if status >= 200 || status == http.StatusSwitchingProtocols {
		w.status = status
	}
	if w.id != "" {
		w.Header().Set("X-Request-Id", w.id)
	}
	if w.api {
		apiHeaders(w.Header(), w.secure)
	}
	if w.shared && (status == http.StatusOK || status == http.StatusNotModified) {
		w.Header().Set("Cache-Control", "public, max-age=60")
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.head {
		return len(data), nil
	}
	return w.ResponseWriter.Write(data)
}

type discardWriter struct{ header http.Header }

func (w discardWriter) Header() http.Header       { return w.header }
func (discardWriter) WriteHeader(int)             {}
func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func apiHeaders(h http.Header, secure bool) {
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Frame-Options", "DENY")
	if secure {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

func (r *Router) render(w http.ResponseWriter, req *http.Request, err error) {
	var e *Error
	var fault *access.Fault
	var limited auth.RateLimited
	switch {
	case errors.As(err, &fault):
		err = &Error{Status: fault.Status, Code: fault.Code, Message: fault.Message}
	case errors.As(err, &limited):
		err = &Error{Status: 429, Code: "rate_limited", Message: "too many attempts", RetryAfter: limited.RetryAfter}
	case errors.Is(err, db.ErrBusy):
		err = busyError()
	}
	id := RequestID(req.Context())
	if !errors.As(err, &e) || e == nil || !e.renderable() {
		r.deps.Log.ErrorContext(req.Context(), "HTTP handler failed", "error", redact.String(err.Error()), "request_id", id)
		e = internalError()
		if errors.Is(req.Context().Err(), context.DeadlineExceeded) {
			e = busyError()
		}
	}
	if response, ok := w.(*responseWriter); ok && response.status != 0 {
		return
	}
	writeError(w, id, e)
}

func busyError() *Error { return &Error{Status: 503, Code: "busy", Message: "try again shortly"} }

func writeError(w http.ResponseWriter, id string, e *Error) {
	if e.Status == http.StatusUnauthorized && e.Authenticate != "" {
		w.Header().Set("WWW-Authenticate", e.Authenticate)
	}
	if e.Status == http.StatusMisdirectedRequest {
		w.WriteHeader(e.Status)
		return
	}
	if e.RetryAfter > 0 {
		w.Header().Set("Retry-After", retrySeconds(e.RetryAfter))
	} else if e.Status == http.StatusServiceUnavailable && e.Code == "busy" {
		w.Header().Set("Retry-After", "1")
	}
	fields := make(FieldErrors, len(e.Fields))
	for key, v := range e.Fields {
		fields[key] = FieldError{Code: redact.String(v.Code), Message: redact.String(v.Message)}
	}
	var details *AgentTimeoutDetails
	if e.Status == http.StatusGatewayTimeout && e.Code == "agent_timeout" && e.AgentTimeout != nil {
		details = &AgentTimeoutDetails{CommandID: redact.String(e.AgentTimeout.CommandID)}
	}
	_ = JSON(w, e.Status, errorBody{Code: redact.String(e.Code), Message: redact.String(e.Message), Fields: fields, Details: details, ID: id})
}

// Responses counts completed HTTP responses by status class from 2xx to 5xx.
func (r *Router) Responses() (counts [4]uint64) {
	for i := range counts {
		counts[i] = r.responses[i].Load()
	}
	return counts
}
