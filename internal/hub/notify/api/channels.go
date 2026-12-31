package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/chat"
	"github.com/watchet-dev/watchet/internal/hub/notify/email"
	"github.com/watchet-dev/watchet/internal/hub/notify/ntfy"
	"github.com/watchet-dev/watchet/internal/hub/notify/pushover"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
	"github.com/watchet-dev/watchet/internal/hub/notify/webhook"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

const (
	channelTable = "notification_channels"
	configColumn = "config"
)

// Channel is the API view of a notification channel; secrets in Config are masked.
type Channel struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Enabled    bool           `json:"enabled"`
	IsDefault  bool           `json:"is_default"`
	Lang       string         `json:"lang"`
	TZ         string         `json:"tz"`
	Config     map[string]any `json:"config"`
	LastStatus string         `json:"last_status"`
	LastError  string         `json:"last_error"`
	LastSentMS *int64         `json:"last_sent_ms"`
	// CreatedBy is the user who added the channel, nil when the hub no longer knows (S0-MEM-6).
	CreatedBy *string `json:"created_by"`
	Created   int64   `json:"created"`
	Updated   int64   `json:"updated"`
}

type channelRow struct {
	Channel
	envelope string
	rid      *string // of the request that adds the channel, not read back
}

const channelColumns = `id, name, type, enabled, is_default, lang, tz, config, last_status, last_error, last_sent_ms,
	created_by, created, updated`

func scanChannel(row interface{ Scan(...any) error }) (channelRow, error) {
	var c channelRow
	err := row.Scan(&c.ID, &c.Name, &c.Type, &c.Enabled, &c.IsDefault, &c.Lang, &c.TZ, &c.envelope, &c.LastStatus,
		&c.LastError, &c.LastSentMS, &c.CreatedBy, &c.Created, &c.Updated)
	return c, err
}

// openConfig decrypts a stored config into its JSON fields.
func (a *Routes) openConfig(c channelRow) (map[string]json.RawMessage, error) {
	plain, err := a.Keys.Open(channelTable, configColumn, c.ID, c.envelope)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(plain, &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

// view masks the config for the caller (S1-API-1, S15-CH-2).
func (a *Routes) view(c channelRow, s scope) Channel { return a.viewWith(c, s, false) }

// viewWith shows a webhook's secret in full when secret is true: in the answer that created or replaced it
// (S15-WH-2).
func (a *Routes) viewWith(c channelRow, s scope, secret bool) Channel {
	out := c.Channel
	out.Config = map[string]any{}
	if c.Type != "telegram" {
		plain, err := a.Keys.Open(channelTable, configColumn, c.ID, c.envelope)
		if err != nil {
			return out
		}
		switch c.Type {
		case "webhook":
			out.Config = webhook.View(plain, s.observer, secret)
		case "ntfy":
			out.Config = ntfy.View(plain, s.observer)
		case "email":
			out.Config = email.View(plain, s.observer)
		case chat.Slack, chat.Discord, chat.GoogleChat:
			out.Config = chat.View(plain, s.observer)
		case "pushover":
			out.Config = pushover.View(plain)
		}
		return out
	}
	fields, err := a.openConfig(c)
	if err != nil {
		return out
	}
	if string(fields["hub_bot"]) == "true" {
		var title string
		_ = json.Unmarshal(fields["chat_title"], &title)
		out.Config["hub_bot"], out.Config["chat_title"] = true, title
	}
	var token string
	if json.Unmarshal(fields["bot_token"], &token) == nil {
		out.Config["bot_token"] = secrets.Mask(token)
	}
	chat := strings.Trim(string(fields["chat_id"]), `"`)
	if chat != "" {
		if s.observer {
			chat = secrets.Mask(chat)
		}
		out.Config["chat_id"] = chat
	}
	return out
}

func (a *Routes) listChannels(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r)
	if err != nil {
		return err
	}
	before, id := int64(math.MaxInt64), ""
	if page.HasCursor() {
		if err := page.DecodeCursor(&before, &id); err != nil {
			return err
		}
	}
	ctx := r.Context()
	s := scopeOf(ctx)
	rows, err := listChannels(ctx, a.DB.Reader(), s, before, id, page.Limit+1)
	if err != nil {
		return err
	}
	items := make([]Channel, 0, len(rows))
	for _, c := range rows {
		items = append(items, a.view(c, s))
	}
	return httpx.WritePage(w, page, items, func(c Channel) []any { return []any{c.Created, c.ID} })
}

func (a *Routes) getChannel(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	s := scopeOf(ctx)
	c, err := readChannel(ctx, a.DB.Reader(), s, r.PathValue("id"))
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, a.view(c, s))
}

type createBody struct {
	Name      string          `json:"name"`
	Type      string          `json:"type"`
	Enabled   *bool           `json:"enabled"`
	IsDefault *bool           `json:"is_default"`
	Lang      string          `json:"lang"`
	TZ        string          `json:"tz"`
	Config    json.RawMessage `json:"config"`
	RID       *string         `json:"rid"` // a repeated request adds no second channel (S0-HTTP-20)
}

func (b createBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	f.Add("name", httpx.NameError(b.Name))
	f.Add("rid", httpx.RIDError(b.RID))
	if b.Lang != "" {
		f.Add("lang", httpx.LanguageError(b.Lang))
	}
	if b.TZ != "" {
		f.Add("tz", httpx.TimeZoneError(b.TZ))
	}
	switch b.Type {
	case "telegram":
		if err := telegram.ValidateConfig(b.Config); err != nil {
			f.Add("config", &httpx.FieldError{Code: "invalid", Message: err.Error()})
		}
	case "webhook", "ntfy", "email", chat.Slack, chat.Discord, chat.GoogleChat, "pushover":
	default:
		f.Add("type", &httpx.FieldError{
			Code: "not_allowed", Message: "supported types: telegram, webhook, ntfy, email, slack, discord, googlechat, pushover",
		})
	}
	return f
}

// newConfig checks a created channel's config by its type and returns the one to store (S15-CH-1).
func newConfig(kind string, raw json.RawMessage) (json.RawMessage, error) {
	var (
		out json.RawMessage
		err error
	)
	switch kind {
	case "webhook":
		out, err = webhook.Create(raw)
	case "ntfy":
		out, err = ntfy.Normalize(raw)
	case "email":
		out, err = email.Normalize(raw)
	case chat.Slack, chat.Discord, chat.GoogleChat:
		out, err = chat.Normalize(kind, raw)
	case "pushover":
		out, err = pushover.Normalize(raw)
	default:
		return raw, nil
	}
	return out, configError(err)
}

// configError reports an invalid config field on config.<field>.
func configError(err error) error {
	var field *notify.ConfigError
	if !errors.As(err, &field) {
		return err
	}
	name := "config"
	if field.Field != "config" {
		name += "." + field.Field
	}
	return invalid(name, field.Code, field.Message)
}

type channelMeta struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

func orDefault(v *bool) bool { return v == nil || *v }

func (a *Routes) createChannel(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[createBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	s := scopeOf(ctx)
	id := db.NewID(a.Clock)
	config, err := newConfig(b.Type, b.Config)
	if err != nil {
		return err
	}
	envelope, err := a.Keys.Seal(channelTable, configColumn, id, config)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(b.Name)
	// A channel speaks the language of whoever adds it unless the form says otherwise (S9-CH-1).
	user, _ := access.UserFrom(ctx)
	lang, tz := cmp.Or(b.Lang, user.Lang, "en"), cmp.Or(b.TZ, user.TZ, "UTC")
	var c channelRow
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, s.manage, s.target); err != nil {
			return err
		}
		if b.RID != nil {
			if c, err = channelByRID(ctx, tx, s, *b.RID); !errors.Is(err, db.ErrNotFound) {
				return err
			}
		}
		count, err := countChannels(ctx, tx, s)
		if err != nil {
			return err
		}
		if err := a.Quota.Check(ctx, tx, s.workspaceID(), "channels", count); err != nil {
			return err
		}
		if b.Type == "email" {
			// Without SMTP settings an email channel could never send (S15-MAIL-1).
			if ok, err := email.Configured(ctx, tx); err != nil {
				return err
			} else if !ok {
				return fault(http.StatusConflict, "smtp_off", "the hub has no SMTP settings")
			}
		}
		if err := insertChannel(ctx, tx, s, channelRow{Channel: Channel{
			ID: id, Name: name, Type: b.Type, Enabled: orDefault(b.Enabled), IsDefault: orDefault(b.IsDefault),
			Lang: lang, TZ: tz, CreatedBy: &user.ID,
		}, envelope: envelope, rid: b.RID}); err != nil {
			return err
		}
		if c, err = readChannel(ctx, tx, s, id); err != nil {
			return err
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "channel.create", WorkspaceID: s.id, TargetType: "channel", TargetID: id,
			Meta: channelMeta{Name: name, Type: b.Type},
		})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, a.viewWith(c, s, true))
}

type patchBody struct {
	Name      *string                    `json:"name"`
	Enabled   *bool                      `json:"enabled"`
	IsDefault *bool                      `json:"is_default"`
	Lang      *string                    `json:"lang"`
	TZ        *string                    `json:"tz"`
	Config    map[string]json.RawMessage `json:"config"`
	// NewSecret replaces a webhook's secret (S15-WH-2).
	NewSecret bool `json:"new_secret"`
}

func (b patchBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	if b.Name != nil {
		f.Add("name", httpx.NameError(*b.Name))
	}
	if b.Lang != nil {
		f.Add("lang", httpx.LanguageError(*b.Lang))
	}
	if b.TZ != nil {
		f.Add("tz", httpx.TimeZoneError(*b.TZ))
	}
	for key, value := range b.Config {
		var text string
		if json.Unmarshal(value, &text) == nil && strings.HasPrefix(text, secrets.MaskPrefix) {
			f.Add("config."+key, &httpx.FieldError{Code: "invalid", Message: "send a new value or omit the field"})
		}
	}
	return f
}

type updateMeta struct {
	Fields []string `json:"fields"`
}

// closes says why an edit ends the alert that the channel does not deliver, "" when it does not (S1-OUT-10).
func closes(b patchBody) string {
	switch {
	case b.Enabled != nil && !*b.Enabled:
		return "channel turned off"
	case len(b.Config) > 0 || b.NewSecret:
		return "channel settings changed"
	}
	return ""
}

func (a *Routes) patchChannel(w http.ResponseWriter, r *http.Request) error {
	b, err := httpx.Decode[patchBody](r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	s := scopeOf(ctx)
	id := r.PathValue("id")
	var c channelRow
	err = a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, s.manage, s.target); err != nil {
			return err
		}
		current, err := readChannel(ctx, tx, s, id)
		if err != nil {
			return err
		}
		var fields []string
		set := func(field string, value any) error {
			fields = append(fields, field)
			return updateChannel(ctx, tx, id, field, value)
		}
		if b.Name != nil && strings.TrimSpace(*b.Name) != current.Name {
			if err := set("name", strings.TrimSpace(*b.Name)); err != nil {
				return err
			}
		}
		if b.Enabled != nil && *b.Enabled != current.Enabled {
			if err := set("enabled", *b.Enabled); err != nil {
				return err
			}
		}
		if b.IsDefault != nil && *b.IsDefault != current.IsDefault {
			if err := set("is_default", *b.IsDefault); err != nil {
				return err
			}
		}
		if b.Lang != nil && *b.Lang != current.Lang {
			if err := set("lang", *b.Lang); err != nil {
				return err
			}
		}
		if b.TZ != nil && *b.TZ != current.TZ {
			if err := set("tz", *b.TZ); err != nil {
				return err
			}
		}
		if len(b.Config) > 0 || b.NewSecret {
			envelope, err := a.mergeConfig(current, b.Config, b.NewSecret)
			if err != nil {
				return err
			}
			if err := updateChannel(ctx, tx, id, "config", envelope); err != nil {
				return err
			}
			if len(b.Config) > 0 {
				fields = append(fields, "config")
			}
			if b.NewSecret {
				fields = append(fields, "secret")
			}
		}
		if len(fields) > 0 {
			if err := updateChannel(ctx, tx, id, "updated", tx.Now().UnixMilli()); err != nil {
				return err
			}
		}
		if reason := closes(b); reason != "" {
			if err := a.Alerts.ChannelClosed(ctx, tx, s.id, id, reason); err != nil {
				return err
			}
		}
		if c, err = readChannel(ctx, tx, s, id); err != nil {
			return err
		}
		if len(fields) == 0 {
			return nil
		}
		slices.Sort(fields)
		return access.Audit(ctx, tx, access.Entry{
			Action: "channel.update", WorkspaceID: s.id, TargetType: "channel", TargetID: id,
			Meta: updateMeta{Fields: fields},
		})
	})
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, a.viewWith(c, s, b.NewSecret))
}

// mergeConfig overlays the sent keys on the stored config, so a client never sends the token back.
func (a *Routes) mergeConfig(current channelRow, changes map[string]json.RawMessage, newSecret bool) (string, error) {
	if newSecret && current.Type != "webhook" {
		return "", invalid("new_secret", "not_allowed", "only a webhook has a secret")
	}
	if current.Type != "telegram" {
		plain, err := a.Keys.Open(channelTable, configColumn, current.ID, current.envelope)
		if err != nil {
			return "", err
		}
		merged, err := mergeTyped(current.Type, plain, changes, newSecret)
		if err != nil {
			return "", configError(err)
		}
		return a.Keys.Seal(channelTable, configColumn, current.ID, merged)
	}
	stored, err := a.openConfig(current)
	if err != nil {
		return "", err
	}
	if string(stored["hub_bot"]) == "true" {
		// The hub wrote this config when the chat was connected; a client cannot point it elsewhere (S9-CH-2).
		return "", invalid("config", "not_allowed", "the config of a hub bot channel cannot be changed")
	}
	for key, value := range changes {
		stored[key] = value
	}
	merged, err := json.Marshal(stored)
	if err != nil {
		return "", err
	}
	if err := telegram.ValidateConfig(merged); err != nil {
		return "", invalid("config", "invalid", err.Error())
	}
	return a.Keys.Seal(channelTable, configColumn, current.ID, merged)
}

// MemberChanged is a workspaces.OnMemberChange hook: a removal that asks for it also turns off the channels the member
// added (S0-MEM-6). The removal itself has checked the caller's right to manage channels.
func (a *Routes) MemberChanged(ctx context.Context, tx *db.Tx, ev workspaces.MemberEvent) error {
	if ev.Kind != "remove" || !ev.DisableChannels {
		return nil
	}
	ids, err := disableChannelsOf(ctx, tx, ev.WorkspaceID, ev.UserID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := a.Alerts.ChannelClosed(ctx, tx, &ev.WorkspaceID, id, "channel turned off"); err != nil {
			return err
		}
		if err := access.Audit(ctx, tx, access.Entry{
			Action: "channel.update", WorkspaceID: &ev.WorkspaceID, TargetType: "channel", TargetID: id,
			Meta: updateMeta{Fields: []string{"enabled"}},
		}); err != nil {
			return err
		}
	}
	return nil
}

func (a *Routes) deleteChannel(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	s := scopeOf(ctx)
	id := r.PathValue("id")
	err := a.DB.Write(ctx, func(tx *db.Tx) error {
		if err := a.Access.Require(ctx, tx, s.manage, s.target); err != nil {
			return err
		}
		c, err := readChannel(ctx, tx, s, id)
		if err != nil {
			return err
		}
		if err := a.Alerts.ChannelClosed(ctx, tx, s.id, id, "channel deleted"); err != nil {
			return err
		}
		if ok, err := notify.DeleteChannel(ctx, tx, s.id, id); err != nil {
			return err
		} else if !ok {
			return db.ErrNotFound
		}
		return access.Audit(ctx, tx, access.Entry{
			Action: "channel.delete", WorkspaceID: s.id, TargetType: "channel", TargetID: id,
			Meta: channelMeta{Name: c.Name, Type: c.Type},
		})
	})
	if err != nil {
		return found(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *Routes) testChannel(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	s := scopeOf(ctx)
	user, _ := access.UserFrom(ctx)
	if err := a.Quota.AllowAction(user.ID, "channels.test"); err != nil {
		return err
	}
	result, err := a.Sender.TestSend(ctx, s.id, r.PathValue("id"), func(tx *db.Tx) error {
		return a.Access.Require(ctx, tx, s.test, s.target)
	})
	if err != nil {
		return found(err)
	}
	return httpx.JSON(w, http.StatusOK, result)
}

// mergeTyped overlays a PATCH on the stored config of a channel of Stage 15 or 16 and checks the result.
func mergeTyped(kind string, plain []byte, changes map[string]json.RawMessage, newSecret bool) (json.RawMessage, error) {
	switch kind {
	case "webhook":
		return webhook.Merge(plain, changes, newSecret)
	case "ntfy":
		return ntfy.Merge(plain, changes)
	case chat.Slack, chat.Discord, chat.GoogleChat:
		return chat.Merge(kind, plain, changes)
	case "pushover":
		return pushover.Merge(plain, changes)
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(plain, &stored); err != nil {
		return nil, err
	}
	maps.Copy(stored, changes)
	merged, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	return email.Normalize(merged)
}
