package api

import (
	"cmp"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/notify"
	"github.com/watchet-dev/watchet/internal/hub/notify/telegram"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

const (
	channelTable = "notification_channels"
	configColumn = "config"
	maskPrefix   = "••••"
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
	Created    int64          `json:"created"`
	Updated    int64          `json:"updated"`
}

type channelRow struct {
	Channel
	envelope string
}

const channelColumns = `id, name, type, enabled, is_default, lang, tz, config, last_status, last_error, last_sent_ms,
	created, updated`

func scanChannel(row interface{ Scan(...any) error }) (channelRow, error) {
	var c channelRow
	err := row.Scan(&c.ID, &c.Name, &c.Type, &c.Enabled, &c.IsDefault, &c.Lang, &c.TZ, &c.envelope, &c.LastStatus,
		&c.LastError, &c.LastSentMS, &c.Created, &c.Updated)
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

// view masks the config for the caller: bot_token always, chat_id for an observer. A hub bot channel shows its
// chat instead of a token (S9-CH-2).
func (a *Routes) view(c channelRow, s scope) Channel {
	out := c.Channel
	out.Config = map[string]any{}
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
}

func (b createBody) Validate() httpx.FieldErrors {
	f := make(httpx.FieldErrors)
	f.Add("name", httpx.NameError(b.Name))
	if b.Lang != "" {
		f.Add("lang", httpx.LanguageError(b.Lang))
	}
	if b.TZ != "" {
		f.Add("tz", httpx.TimeZoneError(b.TZ))
	}
	if b.Type != "telegram" {
		f.Add("type", &httpx.FieldError{Code: "not_allowed", Message: "supported types: telegram"})
	} else if err := telegram.ValidateConfig(b.Config); err != nil {
		f.Add("config", &httpx.FieldError{Code: "invalid", Message: err.Error()})
	}
	return f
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
	envelope, err := a.Keys.Seal(channelTable, configColumn, id, b.Config)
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
		count, err := countChannels(ctx, tx, s)
		if err != nil {
			return err
		}
		if err := a.Quota.Check(ctx, tx, s.workspaceID(), "channels", count); err != nil {
			return err
		}
		if err := insertChannel(ctx, tx, s, channelRow{Channel: Channel{
			ID: id, Name: name, Type: b.Type, Enabled: orDefault(b.Enabled), IsDefault: orDefault(b.IsDefault),
			Lang: lang, TZ: tz,
		}, envelope: envelope}); err != nil {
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
	return httpx.JSON(w, http.StatusCreated, a.view(c, s))
}

type patchBody struct {
	Name      *string                    `json:"name"`
	Enabled   *bool                      `json:"enabled"`
	IsDefault *bool                      `json:"is_default"`
	Lang      *string                    `json:"lang"`
	TZ        *string                    `json:"tz"`
	Config    map[string]json.RawMessage `json:"config"`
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
		if json.Unmarshal(value, &text) == nil && strings.HasPrefix(text, maskPrefix) {
			f.Add("config."+key, &httpx.FieldError{Code: "invalid", Message: "send a new value or omit the field"})
		}
	}
	return f
}

type updateMeta struct {
	Fields []string `json:"fields"`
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
		if len(b.Config) > 0 {
			envelope, err := a.mergeConfig(current, b.Config)
			if err != nil {
				return err
			}
			if err := set("config", envelope); err != nil {
				return err
			}
		}
		if len(fields) > 0 {
			if err := updateChannel(ctx, tx, id, "updated", tx.Now().UnixMilli()); err != nil {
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
	return httpx.JSON(w, http.StatusOK, a.view(c, s))
}

// mergeConfig overlays the sent keys on the stored config, so a client never sends the token back.
func (a *Routes) mergeConfig(current channelRow, changes map[string]json.RawMessage) (string, error) {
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
