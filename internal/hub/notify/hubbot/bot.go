// Package hubbot runs the hub's own Telegram bot: its token, the long poll for updates, and the links that
// connect a chat to it as a notification channel (Stage 9).
package hubbot

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
	"github.com/watchet-dev/watchet/internal/hub/quota"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/settings"
)

// Client is the part of the Bot API the hub bot uses.
type Client interface {
	GetMe(ctx context.Context, token string) (telegram.Bot, error)
	GetUpdates(ctx context.Context, token string, offset int64, timeout time.Duration) ([]telegram.Update, error)
	SendText(ctx context.Context, token string, chat int64, text string) error
}

// States of the bot (S9-BOT-3).
const (
	StateOff          = "off"
	StateStarting     = "starting"
	StateOK           = "ok"
	StateConflict     = "conflict"
	StateUnauthorized = "unauthorized"
	StateUnreachable  = "unreachable"
)

const (
	pollTimeout   = 50 * time.Second
	callTimeout   = 15 * time.Second
	conflictWait  = 30 * time.Second
	refusedWait   = 5 * time.Minute
	firstBackoff  = time.Second
	maxBackoff    = time.Minute
	sealedTable   = "settings"
	sealedColumn  = "telegram_bot_token"
	settingsRowID = "global"
)

// Status is what the hub knows about its bot.
type Status struct {
	Username string
	Token    string // the full token; mask it before it leaves the hub
	State    string
	Error    string
	Checked  time.Time
}

// Service owns the hub's bot.
type Service struct {
	db     *db.DB
	keys   *secrets.Keyring
	client Client
	quota  *quota.Service
	clock  clock.Clock
	log    *slog.Logger

	save   sync.Mutex // serialises token changes, so memory and storage agree
	mu     sync.Mutex
	status Status
	// session ends the current poll or wait when the token changes; protected by mu.
	session       context.Context
	endSession    context.CancelFunc
	cancel        context.CancelFunc
	done          chan struct{}
	offset        int64
	offsetForBot  string
	lastFailState string
}

// New creates the service; Start loads the stored token.
func New(d *db.DB, keys *secrets.Keyring, client Client, q *quota.Service, c clock.Clock, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{db: d, keys: keys, client: client, quota: q, clock: c, log: log, status: Status{State: StateOff}}
}

// Token is the current token, "" without a bot. Hub bot channels send with it (S9-CH-3).
func (s *Service) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status.Token
}

// Username is the bot's username, "" without a bot.
func (s *Service) Username() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status.Username
}

// Status returns a copy of the bot's state.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// Start reads the stored token and starts polling (S9-BOT-4).
func (s *Service) Start(ctx context.Context) error {
	if s.done != nil {
		return errors.New("hubbot: already started")
	}
	sealed, username, err := settings.TelegramBot(ctx, s.db.Reader())
	if err != nil {
		return err
	}
	if sealed != "" {
		token, err := s.keys.Open(sealedTable, sealedColumn, settingsRowID, sealed)
		if err != nil {
			s.log.ErrorContext(ctx, "could not open the stored Telegram bot token", "error", err)
		} else {
			s.use(string(token), username)
		}
	}
	ctx, s.cancel = context.WithCancel(context.WithoutCancel(ctx))
	s.done = make(chan struct{})
	go s.run(ctx)
	return nil
}

// Stop ends polling and waits for the loop.
func (s *Service) Stop(ctx context.Context) error {
	if s.done == nil {
		return nil
	}
	s.cancel()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// use switches to a token in memory and ends the current poll, so the next one uses the new bot at once.
func (s *Service) use(token, username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := StateStarting
	if token == "" {
		state = StateOff
	}
	s.status = Status{Username: username, Token: token, State: state}
	s.lastFailState = ""
	if s.endSession != nil {
		s.endSession()
	}
}

// current returns the token and a context that ends when the token changes or the service stops.
func (s *Service) current(parent context.Context) (string, context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == nil || s.session.Err() != nil {
		s.session, s.endSession = context.WithCancel(parent)
	}
	return s.status.Token, s.session
}

func (s *Service) run(ctx context.Context) {
	defer close(s.done)
	token, _ := s.current(ctx)
	if token != "" {
		s.refreshUsername(ctx, token)
	}
	backoff := firstBackoff
	for ctx.Err() == nil {
		token, session := s.current(ctx)
		if token == "" {
			<-session.Done()
			continue
		}
		if s.offsetForBot != token {
			s.offset, s.offsetForBot = 0, token
		}
		updates, err := s.client.GetUpdates(session, token, s.offset, pollTimeout)
		if session.Err() != nil {
			continue
		}
		if err != nil {
			s.wait(session, s.failed(ctx, token, err, &backoff))
			continue
		}
		backoff = firstBackoff
		s.answered(token, StateOK, "")
		for _, u := range updates {
			if err := s.handle(ctx, token, u); err != nil {
				s.log.ErrorContext(ctx, "could not handle a Telegram update", "error", err)
				s.wait(session, firstBackoff)
				break
			}
			s.offset = u.ID + 1
		}
	}
}

// failed records a failed poll and returns how long to wait before the next one (S9-BOT-3).
func (s *Service) failed(ctx context.Context, token string, err error, backoff *time.Duration) time.Duration {
	state, delay := StateUnreachable, *backoff
	switch telegram.Status(err) {
	case http.StatusConflict:
		state, delay = StateConflict, conflictWait
	case http.StatusUnauthorized, http.StatusNotFound:
		state, delay = StateUnauthorized, refusedWait
	default:
		*backoff = min(*backoff*2, maxBackoff)
	}
	if s.answered(token, state, err.Error()) {
		s.log.WarnContext(ctx, "the hub's Telegram bot cannot receive messages", "state", state, "error", err.Error())
	}
	return delay
}

// answered stores the outcome of a poll for the token it used; it reports a change to a failing state.
func (s *Service) answered(token, state, detail string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Token != token {
		return false
	}
	s.status.State, s.status.Error, s.status.Checked = state, detail, s.clock.Now()
	if state == StateOK {
		s.lastFailState = ""
		return false
	}
	changed := s.lastFailState != state
	s.lastFailState = state
	return changed
}

func (s *Service) wait(ctx context.Context, d time.Duration) {
	timer := s.clock.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C():
	}
}

// refreshUsername updates the stored username from getMe; an unreachable Telegram keeps the stored one.
func (s *Service) refreshUsername(ctx context.Context, token string) {
	call, cancel := clock.WithTimeout(ctx, s.clock, callTimeout)
	defer cancel()
	bot, err := s.client.GetMe(call, token)
	if err != nil || bot.Username == "" || bot.Username == s.Username() {
		return
	}
	s.save.Lock()
	defer s.save.Unlock()
	err = s.db.Write(ctx, func(tx *db.Tx) error {
		sealed, _, err := settings.TelegramBot(ctx, tx)
		if err != nil || sealed == "" {
			return err
		}
		return settings.SetTelegramBot(ctx, tx, sealed, bot.Username)
	})
	if err != nil {
		s.log.ErrorContext(ctx, "could not store the Telegram bot's username", "error", err)
		return
	}
	s.mu.Lock()
	if s.status.Token == token {
		s.status.Username = bot.Username
	}
	s.mu.Unlock()
}
