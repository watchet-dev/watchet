package hubbot

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	notifyapi "github.com/watchet-dev/watchet/internal/hub/notify/api"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/settings"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	root     = "/api/watchet"
	linkLife = 15 * time.Minute
)

// Routes serves the bot settings and the link routes.
type Routes struct {
	Bot    *Service
	Access *access.Service
}

var alertsManage = access.Permitted(workspaces.PermAlertsManage)

// The confirmed actions: without the bot, every chat linked to it goes silent (S9-BOT-5).
const (
	updateAction = "telegram_bot.update"
	deleteAction = "telegram_bot.delete"
)

// Register adds the actions and mounts the routes.
func (a *Routes) Register(r *httpx.Router) error {
	for _, name := range []string{updateAction, deleteAction} {
		if err := a.Access.RegisterAction(access.Action{Name: name, Policy: access.Admin, Write: true, Confirm: true, Code: true}); err != nil {
			return err
		}
	}
	r.Handle("GET "+root+"/hub/telegram-bot", access.Admin, a.getBot)
	r.Handle("PUT "+root+"/hub/telegram-bot", access.Admin, a.putBot, httpx.Confirm(updateAction))
	r.Handle("DELETE "+root+"/hub/telegram-bot", access.Admin, a.deleteBot, httpx.Confirm(deleteAction))
	r.Handle("GET "+root+"/telegram-bot", access.Session, a.getUsername)
	ws := r.Workspace(root + "/w/{ws}")
	ws.Handle("POST /telegram-links", alertsManage, a.createLink)
	ws.Handle("GET /telegram-links/{id}", alertsManage, a.getLink)
	r.Handle("POST "+root+"/hub/telegram-links", access.Admin, a.createLink)
	r.Handle("GET "+root+"/hub/telegram-links/{id}", access.Admin, a.getLink)
	return nil
}

// BotView is the admin view of the hub's bot (S9-BOT-1).
type BotView struct {
	Username  string `json:"username"`
	Token     string `json:"token"`
	State     string `json:"state"`
	Error     string `json:"error"`
	CheckedMS *int64 `json:"checked_ms"`
}

func view(st Status) BotView {
	out := BotView{Username: st.Username, State: st.State, Error: st.Error}
	if st.Token != "" {
		out.Token = secrets.Mask(st.Token)
	}
	if !st.Checked.IsZero() {
		ms := st.Checked.UnixMilli()
		out.CheckedMS = &ms
	}
	return out
}

func (a *Routes) getBot(w http.ResponseWriter, _ *http.Request) error {
	return httpx.JSON(w, http.StatusOK, view(a.Bot.Status()))
}

func (a *Routes) getUsername(w http.ResponseWriter, _ *http.Request) error {
	return httpx.JSON(w, http.StatusOK, struct {
		Username string `json:"username"`
	}{a.Bot.Username()})
}

type tokenBody struct {
	Token string `json:"token"`
}

func (b tokenBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	if !telegram.ValidToken(strings.TrimSpace(b.Token)) {
		f.Add("token", &httpx.FieldError{Code: "invalid", Message: "expected a Bot API token"})
	}
	return f
}

type botMeta struct {
	Username string `json:"username"`
}

func (a *Routes) putBot(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[tokenBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	// The write burns the token; checking it first keeps an unconfirmed request away from Telegram.
	if err := a.Access.CheckConfirm(ctx, updateAction, settingsRowID); err != nil {
		return err
	}
	token := strings.TrimSpace(b.Token)
	bot, err := a.Bot.check(ctx, token)
	if err != nil {
		return err
	}
	s := a.Bot
	sealed, err := s.keys.Seal(sealedTable, sealedColumn, settingsRowID, []byte(token))
	if err != nil {
		return err
	}
	s.save.Lock()
	defer s.save.Unlock()
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, updateAction, ""); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, updateAction, settingsRowID); err != nil {
			return err
		}
		if err := settings.SetTelegramBot(ctx, tx, sealed, bot.Username); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: updateAction, TargetType: "settings", TargetID: settingsRowID, Meta: botMeta{Username: bot.Username},
		})
	})
	if err != nil {
		return err
	}
	s.use(token, bot.Username)
	return httpx.JSON(w, http.StatusOK, view(s.Status()))
}

// check asks Telegram whether a token belongs to a bot (S9-BOT-1).
func (s *Service) check(ctx context.Context, token string) (telegram.Bot, error) {
	call, cancel := clock.WithTimeout(ctx, s.clock, callTimeout)
	defer cancel()
	bot, err := s.client.GetMe(call, token)
	switch status := telegram.Status(err); {
	case err == nil && bot.Username != "":
		return bot, nil
	case status == http.StatusUnauthorized || status == http.StatusNotFound:
		return bot, &httpx.Error{
			Status: http.StatusBadRequest, Code: "validation", Message: "invalid fields",
			Fields: httpx.FieldErrors{"token": {Code: "rejected", Message: "Telegram refused this token"}},
		}
	case ctx.Err() != nil:
		return bot, ctx.Err()
	default:
		return bot, &httpx.Error{Status: http.StatusBadGateway, Code: "telegram_unreachable", Message: "could not reach Telegram"}
	}
}

func (a *Routes) deleteBot(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	s := a.Bot
	s.save.Lock()
	defer s.save.Unlock()
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, deleteAction, ""); err != nil {
			return err
		}
		if err := a.Access.RequireConfirm(ctx, tx, deleteAction, settingsRowID); err != nil {
			return err
		}
		_, username, err := settings.TelegramBot(ctx, tx)
		if err != nil {
			return err
		}
		if err := settings.SetTelegramBot(ctx, tx, "", ""); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: deleteAction, TargetType: "settings", TargetID: settingsRowID, Meta: botMeta{Username: username},
		})
	})
	if err != nil {
		return err
	}
	s.use("", "")
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// scope is the workspace of a link route, or the hub for /hub/ routes.
type scope struct {
	id     *string
	manage string
}

func scopeOf(ctx context.Context) scope {
	if ws, _, ok := access.WorkspaceFrom(ctx); ok {
		return scope{id: &ws.ID, manage: "channel.manage"}
	}
	return scope{manage: notifyapi.HubManage}
}

func (s scope) target() string {
	if s.id == nil {
		return ""
	}
	return *s.id
}

type linkBody struct {
	Name      string `json:"name"`
	Lang      string `json:"lang"`
	TZ        string `json:"tz"`
	Enabled   *bool  `json:"enabled"`
	IsDefault *bool  `json:"is_default"`
	Group     bool   `json:"group"`
}

func (b linkBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	if strings.TrimSpace(b.Name) != "" {
		f.Add("name", httpx.NameError(b.Name))
	}
	if b.Lang != "" {
		f.Add("lang", httpx.LanguageError(b.Lang))
	}
	if b.TZ != "" {
		f.Add("tz", httpx.TimeZoneError(b.TZ))
	}
	return f
}

// LinkView is a link as the channel form polls it (S9-LNK-1, S9-LNK-2).
type LinkView struct {
	ID        string  `json:"id"`
	URL       string  `json:"url,omitempty"`
	Bot       string  `json:"bot"`
	Group     bool    `json:"group"`
	ExpiresMS int64   `json:"expires_ms"`
	State     string  `json:"state"`
	Error     string  `json:"error"`
	ChannelID *string `json:"channel_id"`
}

func (s *Service) linkView(l link, now time.Time) LinkView {
	v := LinkView{
		ID: l.ID, Bot: s.Username(), Group: l.Group, ExpiresMS: l.ExpiresMS, State: "waiting", Error: l.Error,
		ChannelID: l.ChannelID,
	}
	switch {
	case l.ChannelID != nil:
		v.State, v.Error = "connected", ""
	case l.Error != "":
		v.State = "failed"
	case now.UnixMilli() >= l.ExpiresMS:
		v.State = "expired"
	}
	return v
}

func orTrue(v *bool) bool { return v == nil || *v }

func (a *Routes) createLink(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[linkBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	s, sc := a.Bot, scopeOf(ctx)
	user, _ := access.UserFrom(ctx)
	if err := s.quota.AllowAction(user.ID, "channels.link"); err != nil {
		return err
	}
	bot := s.Username()
	if bot == "" {
		return &httpx.Error{Status: http.StatusConflict, Code: "telegram_bot_off", Message: "the hub has no Telegram bot"}
	}
	code, hash, err := newCode()
	if err != nil {
		return err
	}
	l := link{
		ID: db.NewID(s.clock), WorkspaceID: sc.id, CreatedBy: user.ID, Name: strings.TrimSpace(b.Name),
		Lang: cmp.Or(b.Lang, user.Lang, "en"), TZ: cmp.Or(b.TZ, user.TZ, "UTC"), Enabled: orTrue(b.Enabled),
		IsDefault: orTrue(b.IsDefault), Group: b.Group,
	}
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, sc.manage, sc.target()); err != nil {
			return err
		}
		count, err := countChannels(ctx, tx, sc.id)
		if err != nil {
			return err
		}
		if err := s.quota.Check(ctx, tx, sc.target(), "channels", count); err != nil {
			return err
		}
		if err := pruneLinks(ctx, tx); err != nil {
			return err
		}
		l.ExpiresMS = tx.Now().Add(linkLife).UnixMilli()
		return insertLink(ctx, tx, l, hash)
	})
	if err != nil {
		return err
	}
	out := s.linkView(l, s.clock.Now())
	start := "start"
	if l.Group {
		start = "startgroup"
	}
	out.URL = "https://t.me/" + bot + "?" + start + "=" + code
	return httpx.JSON(w, http.StatusCreated, out)
}

// newCode returns 32 characters of [A-Za-z0-9_-] and their SHA-256 (S9-LNK-1).
func newCode() (string, []byte, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	code := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(code))
	return code, hash[:], nil
}

func (a *Routes) getLink(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	sc := scopeOf(ctx)
	l, err := linkByID(ctx, a.Bot.db.Reader(), sc.id, r.PathValue("id"))
	if errors.Is(err, db.ErrNotFound) {
		return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, a.Bot.linkView(l, a.Bot.clock.Now()))
}
