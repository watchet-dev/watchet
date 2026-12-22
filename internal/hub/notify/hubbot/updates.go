package hubbot

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerttext"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
	"github.com/watchet-dev/watchet/internal/hub/users"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`)

// handle acts on one update. An error leaves the update unconfirmed, so Telegram sends it again.
func (s *Service) handle(ctx context.Context, token string, u telegram.Update) error {
	if u.Callback != nil {
		return s.press(ctx, token, u.Callback)
	}
	m := u.Message
	if m == nil {
		return nil
	}
	if m.MigrateToChatID != 0 {
		return s.migrate(ctx, m.Chat.ID, m.MigrateToChatID)
	}
	code, ok := startCode(m.Text, s.Username())
	if !ok {
		return nil
	}
	var reply string
	if code == "" {
		if m.Chat.Type != "private" {
			return nil
		}
		reply = senderLocale(m).BotHelp()
	} else {
		var err error
		if reply, err = s.link(ctx, token, code, m); err != nil {
			return err
		}
	}
	call, cancel := clock.WithTimeout(ctx, s.clock, callTimeout)
	defer cancel()
	if err := s.client.SendText(call, token, m.Chat.ID, reply); err != nil {
		s.log.WarnContext(ctx, "the hub's Telegram bot could not reply", "error", err.Error())
	}
	return nil
}

// startCode reads "/start <code>" and "/start@<bot> <code>"; ok is false for any other message.
func startCode(text, bot string) (code string, ok bool) {
	command, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	command, addressee, addressed := strings.Cut(command, "@")
	if command != "/start" || addressed && !strings.EqualFold(addressee, bot) {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// senderLocale answers in the sender's Telegram language when no link says otherwise.
func senderLocale(m *telegram.Incoming) alerttext.Locale {
	lang := ""
	if m.From != nil {
		lang = m.From.LanguageCode
	}
	return alerttext.New(alerttext.TelegramLang(lang), "")
}

// link connects the chat of m, written to the bot of token, with the link of code and returns the reply
// (S9-LNK-3, S9-LNK-4, S9-LNK-5).
func (s *Service) link(ctx context.Context, token, code string, m *telegram.Incoming) (string, error) {
	if !codePattern.MatchString(code) {
		return senderLocale(m).LinkInvalid(), nil
	}
	hash := sha256.Sum256([]byte(code))
	var reply string
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		l, err := linkByHash(ctx, tx, hash[:])
		if errors.Is(err, db.ErrNotFound) {
			reply = senderLocale(m).LinkInvalid()
			return nil
		}
		if err != nil {
			return err
		}
		locale := alerttext.New(l.Lang, l.TZ)
		if l.ChannelID != nil {
			reply = locale.LinkUsed()
			if *l.ChatID != m.Chat.ID {
				return nil
			}
			if exists, err := channelExists(ctx, tx, l.WorkspaceID, *l.ChannelID); err != nil || !exists {
				return err
			}
			name, err := scopeName(ctx, tx, l.WorkspaceID)
			reply = locale.Linked(name)
			return err
		}
		if tx.Now().UnixMilli() >= l.ExpiresMS {
			reply = locale.LinkExpired()
			return nil
		}
		failure, err := s.allowed(ctx, tx, l)
		if err != nil {
			return err
		}
		switch failure {
		case "forbidden":
			reply = locale.LinkForbidden()
			return failLink(ctx, tx, l.ID, failure)
		case "channel_limit":
			reply = locale.LinkLimit()
			return failLink(ctx, tx, l.ID, failure)
		}
		if err := s.connect(ctx, tx, token, l, m); err != nil {
			return err
		}
		name, err := scopeName(ctx, tx, l.WorkspaceID)
		reply = locale.Linked(name)
		return err
	})
	return reply, err
}

// allowed rechecks the link's author and the channel quota at the moment the link is used (S9-LNK-5).
func (s *Service) allowed(ctx context.Context, tx *db.Tx, l link) (string, error) {
	u, err := users.ByID(ctx, tx, l.CreatedBy)
	if errors.Is(err, db.ErrNotFound) {
		return "forbidden", nil
	}
	if err != nil {
		return "", err
	}
	if u.Disabled {
		return "forbidden", nil
	}
	if l.WorkspaceID == nil {
		if !u.IsAdmin {
			return "forbidden", nil
		}
	} else if ok, err := mayManage(ctx, tx, *l.WorkspaceID, u.ID); err != nil || !ok {
		return "forbidden", err
	}
	return s.underQuota(ctx, tx, l.WorkspaceID)
}

func mayManage(ctx context.Context, tx *db.Tx, workspaceID, userID string) (bool, error) {
	w, err := workspaces.ByID(ctx, tx, workspaceID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil || w.Status != workspaces.Active {
		return false, err
	}
	member, err := workspaces.MemberByID(ctx, tx, workspaceID, userID)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return err == nil && member.Can(workspaces.PermAlertsManage), err
}

// underQuota returns "channel_limit" when the scope has no room for another channel (S1-QTA-1).
func (s *Service) underQuota(ctx context.Context, tx *db.Tx, workspaceID *string) (string, error) {
	count, err := countChannels(ctx, tx, workspaceID)
	if err != nil {
		return "", err
	}
	scope := ""
	if workspaceID != nil {
		scope = *workspaceID
	}
	err = s.quota.Check(ctx, tx, scope, "channels", count)
	var refused *httpx.Error
	if errors.As(err, &refused) && refused.Status == http.StatusConflict {
		return "channel_limit", nil
	}
	return "", err
}

type channelMeta struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// connect creates the channel of a link for the chat of m, bound to the bot that received the message.
func (s *Service) connect(ctx context.Context, tx *db.Tx, token string, l link, m *telegram.Incoming) error {
	title := chatTitle(m.Chat)
	cfg, err := json.Marshal(telegram.HubConfig{
		HubBot: true, BotID: telegram.BotID(token), ChatID: m.Chat.ID, ChatTitle: title,
	})
	if err != nil {
		return err
	}
	c := newChannel{
		ID: db.NewID(s.clock), WorkspaceID: l.WorkspaceID, Name: channelName(l.Name, title, m), Enabled: l.Enabled,
		IsDefault: l.IsDefault, Lang: l.Lang, TZ: l.TZ, CreatedBy: l.CreatedBy,
	}
	if c.Config, err = s.keys.Seal(channelTable, configColumn, c.ID, cfg); err != nil {
		return err
	}
	if err := insertChannel(ctx, tx, c); err != nil {
		return err
	}
	if err := connectLink(ctx, tx, l.ID, m.Chat.ID, c.ID); err != nil {
		return err
	}
	return access.Audit(ctx, tx, access.Entry{
		Actor: l.CreatedBy, Action: "channel.create", WorkspaceID: l.WorkspaceID, TargetType: "channel", TargetID: c.ID,
		Meta: channelMeta{Name: c.Name, Type: "telegram"},
	})
}

// chatTitle is a group's title, or the name of a private chat.
func chatTitle(c telegram.Chat) string {
	if c.Title != "" {
		return clean(c.Title)
	}
	return clean(c.FirstName + " " + c.LastName)
}

// channelName is the link's name, else the group's title, else the sender's name (S9-LNK-3).
func channelName(name, title string, m *telegram.Incoming) string {
	if name != "" {
		return name
	}
	if m.Chat.Title == "" && m.From != nil {
		title = clean(m.From.FirstName + " " + m.From.LastName)
	}
	if title == "" {
		return "Telegram"
	}
	return title
}

// clean makes a Telegram name a valid channel name: no control characters, at most 80 characters.
func clean(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
	for utf8.RuneCountInString(s) > 80 {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return strings.TrimSpace(s)
}

func scopeName(ctx context.Context, q db.Querier, workspaceID *string) (string, error) {
	if workspaceID == nil {
		return "", nil
	}
	w, err := workspaces.ByID(ctx, q, *workspaceID)
	return w.Name, err
}

// unreadableChannel marks a Telegram channel whose config cannot be opened. Its chat is sealed in that config, so
// the hub cannot tell whether it belonged to the migrated group: the text holds for any of them (S9-LNK-6).
const unreadableChannel = "telegram: the channel settings cannot be read, connect this chat again"

// migrate moves the hub bot channels and links of a group to the supergroup it became (S9-LNK-6).
func (s *Service) migrate(ctx context.Context, from, to int64) error {
	var unreadable []string
	err := s.db.Write(ctx, func(tx *db.Tx) error {
		unreadable = unreadable[:0]
		if err := moveLinks(ctx, tx, from, to); err != nil {
			return err
		}
		channels, err := telegramChannels(ctx, tx)
		if err != nil {
			return err
		}
		for _, c := range channels {
			plain, err := s.keys.Open(channelTable, configColumn, c.ID, c.Config)
			if err != nil {
				unreadable = append(unreadable, c.ID)
				if err := markChannelFailed(ctx, tx, c.ID, unreadableChannel); err != nil {
					return err
				}
				continue
			}
			cfg, ok := telegram.ParseHubConfig(plain)
			if !ok || cfg.ChatID != from {
				continue
			}
			cfg.ChatID = to
			raw, err := json.Marshal(cfg)
			if err != nil {
				return err
			}
			sealed, err := s.keys.Seal(channelTable, configColumn, c.ID, raw)
			if err != nil {
				return err
			}
			if err := setChannelConfig(ctx, tx, c.ID, sealed); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range unreadable {
		s.log.WarnContext(ctx, "a Telegram channel config cannot be read during a group migration; marked for reconnecting", "channel", id)
	}
	return nil
}
