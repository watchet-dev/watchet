// Package httpx routes hub requests and applies the API's HTTP conventions.
package httpx

import (
	"errors"
	"net/http"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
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

type route struct{ hosts HostClass }

// RouteOption configures a route at registration.
type RouteOption func(*route)

// Hosts assigns the route's host class.
func Hosts(c HostClass) RouteOption { return func(r *route) { r.hosts = c } }

// RouterDeps supplies cross-cutting policy state.
type RouterDeps struct{}

// Router owns registration and dispatch.
type Router struct {
	mux    *http.ServeMux
	frozen bool
}

// NewRouter creates a router with registration open.
func NewRouter(_ RouterDeps) *Router { return &Router{mux: http.NewServeMux()} }

// Handle registers one route with its policy.
func (r *Router) Handle(pattern string, p access.Policy, h Handler, opts ...RouteOption) {
	if r.frozen {
		panic(errors.New("route registry is frozen"))
	}
	if p.Name() == "" {
		panic(errors.New("route policy is required"))
	}
	resolved := route{}
	for _, opt := range opts {
		opt(&resolved)
	}
	r.mux.HandleFunc(pattern, func(w http.ResponseWriter, req *http.Request) {
		if err := h(w, req); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	})
}

// Freeze completes route registration.
func (r *Router) Freeze() { r.frozen = true }

// Frozen reports whether route registration has finished.
func (r *Router) Frozen() bool { return r.frozen }

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) { r.mux.ServeHTTP(w, req) }

// NewServer applies the hub's HTTP limits.
func NewServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 16 << 10,
	}
}
