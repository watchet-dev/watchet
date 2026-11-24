package setup

import (
	"crypto/subtle"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/account"
	"github.com/watchet-dev/watchet/internal/hub/auth"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
	"github.com/watchet-dev/watchet/internal/redact"
)

// Options supplies startup settings and the app's runtime origin update.
type Options struct {
	DB                      *db.DB
	Auth                    *auth.Service
	Workspaces              *workspaces.Service
	Clock                   clock.Clock
	Log                     *slog.Logger
	Started                 time.Time
	Public, Machine, Listen string
	OriginLocked            bool
	NormalizeOrigin         func(string) (string, error)
	Complete                func(public, machine string)
}

// Service owns the one-time setup code and rate limit.
type Service struct {
	o        Options
	failures *ratelimit.Limiter
	mu       sync.Mutex
	code     string
	warned   bool
}

// New constructs a setup service without generating or logging a code.
func New(o Options) *Service {
	return &Service{o: o, failures: ratelimit.New(o.Clock, ratelimit.Rule{Name: "setup", Events: 10, Per: 15 * time.Minute}, 4096)}
}

// Register adds the setup routes before the server starts.
func (s *Service) Register(r *httpx.Router) {
	r.Handle("GET /api/watchet/setup/status", access.Public, s.status)
	r.Handle("POST /api/watchet/setup", access.Public, s.setup)
}

// Start generates and displays the code when initial setup is still required.
func (s *Service) Start(required bool) {
	if !required {
		return
	}
	code := newCode()
	s.mu.Lock()
	s.code = NormalizeCode(code)
	s.mu.Unlock()
	origin := s.o.Public
	if origin == "" {
		origin = "http://" + s.o.Listen
	}
	page, err := url.Parse(origin)
	if err == nil {
		page.Path = "/setup"
		s.o.Log.Info("open the setup page", "url", redact.URL(page))
	}
	s.o.Log.Info("use this one-time setup code", "setup_code", redact.Allow(code))
}

func (s *Service) status(w http.ResponseWriter, r *http.Request) error {
	required, err := users.Empty(r.Context(), s.o.DB.Reader())
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Required bool `json:"required"`
	}{required})
}

type setupBody struct {
	Code          string  `json:"code"`
	Email         string  `json:"email"`
	Password      string  `json:"password"`
	Name          string  `json:"name"`
	Lang          string  `json:"lang"`
	TZ            string  `json:"tz"`
	WorkspaceName string  `json:"workspace_name"`
	Slug          *string `json:"workspace_slug"`
	PublicURL     *string `json:"public_url"`

	originLocked bool
	origin       string
	normalize    func(string) (string, error)
}

func (req *setupBody) Validate() httpx.FieldErrors {
	fields := make(httpx.FieldErrors)
	if _, ok := auth.NormalizeEmail(req.Email); !ok {
		fields["email"] = httpx.FieldError{Code: "invalid", Message: "expected an email address"}
	}
	fields.Add("password", httpx.PasswordError(req.Password))
	fields.Add("name", httpx.NameError(req.Name))
	fields.Add("lang", httpx.LanguageError(req.Lang))
	fields.Add("tz", httpx.TimeZoneError(req.TZ))
	fields.Add("workspace_name", httpx.NameError(req.WorkspaceName))
	if req.Slug != nil {
		fields.Add("workspace_slug", httpx.SlugError(*req.Slug))
	}
	switch {
	case req.originLocked && req.PublicURL != nil && *req.PublicURL != req.origin:
		fields["public_url"] = httpx.FieldError{Code: "mismatch", Message: "public URL is configured by the hub"}
	case !req.originLocked && (req.PublicURL == nil || *req.PublicURL == ""):
		fields["public_url"] = httpx.FieldError{Code: "required", Message: "public URL is required"}
	case !req.originLocked:
		normalized, err := req.normalize(*req.PublicURL)
		if err != nil {
			fields["public_url"] = httpx.FieldError{Code: "invalid", Message: "expected a valid public origin"}
		} else {
			req.origin = normalized
		}
	}
	return fields
}

func setupDone() *httpx.Error {
	return &httpx.Error{Status: 403, Code: "setup_done", Message: "setup is already complete"}
}

func invalidCode() *httpx.Error {
	return &httpx.Error{Status: 403, Code: "setup_code_invalid", Message: "invalid setup code"}
}

func (s *Service) validCode(code string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !now.Before(s.o.Started.Add(time.Hour)) {
		if !s.warned {
			s.warned = true
			s.o.Log.Warn("setup code expired; restart the hub for a new code")
		}
		return false
	}
	return s.code != "" && subtle.ConstantTimeCompare([]byte(s.code), []byte(code)) == 1
}

func (s *Service) setup(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	ip := httpx.ClientIP(ctx)
	key := ratelimit.IPKey(ip)
	ok, retry := s.failures.Check(key)
	if !ok {
		return auth.RateLimited{RetryAfter: retry}
	}
	empty, err := users.Empty(ctx, s.o.DB.Reader())
	if err != nil {
		return err
	}
	if !empty {
		return setupDone()
	}
	request := setupBody{originLocked: s.o.OriginLocked, origin: s.o.Public, normalize: s.o.NormalizeOrigin}
	if err := httpx.DecodeInto(r, &request); err != nil {
		return err
	}
	code := NormalizeCode(request.Code)
	if !s.validCode(code, s.o.Clock.Now()) {
		empty, err := users.Empty(ctx, s.o.DB.Reader())
		if err != nil {
			return err
		}
		if !empty {
			return setupDone()
		}
		s.failures.Charge(key)
		return invalidCode()
	}

	hash, err := s.o.Auth.HashPassword(ctx, request.Password)
	if err != nil {
		return err
	}
	var (
		created  auth.Session
		token    string
		response account.Me
	)
	public, machine := request.origin, s.o.Machine
	if machine == "" {
		machine = public
	}
	email, _ := auth.NormalizeEmail(request.Email)
	name := strings.TrimSpace(request.WorkspaceName)
	var slug string
	if request.Slug == nil {
		slug = workspaces.DeriveSlug(name)
	} else {
		slug = *request.Slug
	}

	err = s.o.DB.Write(ctx, func(tx *db.Tx) error {
		empty, err := users.Empty(ctx, tx)
		if err != nil {
			return err
		}
		if !empty {
			return setupDone()
		}
		if !s.validCode(code, tx.Now()) {
			s.failures.Charge(key)
			return invalidCode()
		}
		u := users.NewUser{
			ID: db.NewID(s.o.Clock), Email: email, PasswordHash: hash, Name: strings.TrimSpace(request.Name),
			TZ: request.TZ, Lang: request.Lang, IsAdmin: true,
		}
		if err := users.Create(ctx, tx, u); err != nil {
			return err
		}
		workspace := db.NewID(s.o.Clock)
		if err := workspaces.Create(ctx, tx, workspace, name, slug); err != nil {
			return err
		}
		workspaceRow, err := workspaces.ByID(ctx, tx, workspace)
		if err != nil {
			return err
		}
		if err := s.o.Workspaces.RunCreate(ctx, tx, workspaceRow); err != nil {
			return err
		}
		if err := workspaces.AddMember(ctx, tx, workspace, u.ID, "developer"); err != nil {
			return err
		}
		if !s.o.OriginLocked {
			values, err := settings.Get(ctx, tx)
			if err != nil {
				return err
			}
			values.PublicURL = public
			if err := settings.Save(ctx, tx, values); err != nil {
				return err
			}
		}
		created, token, err = s.o.Auth.NewSession(ctx, tx, u.ID, ip, r.UserAgent())
		if err != nil {
			return err
		}
		if err := access.Audit(ctx, tx, access.Entry{Actor: u.ID, Action: "setup.complete", TargetType: "user", TargetID: u.ID, Meta: struct {
			Email string `json:"email"`
		}{email}}); err != nil {
			return err
		}
		if err := access.Audit(ctx, tx, access.Entry{Actor: u.ID, Action: "workspace.create", WorkspaceID: &workspace, TargetType: "workspace", TargetID: workspace, Meta: struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
		}{name, slug}}); err != nil {
			return err
		}
		response, err = account.ReadMe(ctx, tx, users.User{NewUser: u, Created: tx.Now().UnixMilli()}, created, public, machine)
		if err != nil {
			return err
		}
		tx.AfterCommit(func() {
			s.mu.Lock()
			s.code = ""
			s.mu.Unlock()
			s.o.Complete(public, machine)
		})
		return nil
	})
	if err != nil {
		return err
	}
	auth.WriteCookie(w, strings.HasPrefix(public, "https://"), token, time.UnixMilli(created.ExpiresMS).Sub(s.o.Clock.Now()))
	return httpx.JSON(w, http.StatusCreated, response)
}

// ReportLimits writes the setup limiter's rejected decision count.
func (s *Service) ReportLimits(counts map[string]uint64) { s.failures.Report(counts) }
