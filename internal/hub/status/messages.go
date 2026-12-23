package status

import (
	"context"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

const maxMessage = 1000

// MessageInput is the body of a new incident message.
type MessageInput struct {
	Text string  `json:"text"`
	RID  *string `json:"rid"`
}

// Validate checks everything that needs no database.
func (i MessageInput) Validate() httpx.FieldErrors {
	errs := httpx.FieldErrors{}
	text := strings.TrimSpace(i.Text)
	if text == "" {
		errs.Add("text", problem("required", "write a message"))
	}
	if len([]rune(text)) > maxMessage {
		errs.Add("text", problem("too_long", "expected at most 1000 characters"))
	}
	errs.Add("rid", httpx.RIDError(i.RID))
	return errs
}

// Messages returns what the team told visitors about an incident, the oldest first.
func (*Service) Messages(ctx context.Context, q db.Querier, ws, incident string) ([]Message, error) {
	if err := alerting.IncidentExists(ctx, q, ws, incident); err != nil {
		return nil, err
	}
	found, err := messagesOf(ctx, q, ws, []string{incident})
	return append([]Message{}, found...), err
}

// AddMessage tells visitors about an incident (S21-INC-2); a repeated request adds nothing.
func (s *Service) AddMessage(ctx context.Context, tx *db.Tx, ws, actor, incident string, in MessageInput) error {
	if err := alerting.IncidentExists(ctx, tx, ws, incident); err != nil {
		return err
	}
	m := Message{ID: db.NewID(s.clock), incident: incident, Text: strings.TrimSpace(in.Text), Created: tx.Now().UnixMilli()}
	if added, err := insertMessage(ctx, tx, ws, m, in.RID); err != nil || !added {
		return err
	}
	return s.auditMessage(ctx, tx, ws, actor, "message.create", incident)
}

// DeleteMessage takes a message back.
func (s *Service) DeleteMessage(ctx context.Context, tx *db.Tx, ws, actor, incident, id string) error {
	if err := deleteMessage(ctx, tx, ws, incident, id); err != nil {
		return err
	}
	return s.auditMessage(ctx, tx, ws, actor, "message.delete", incident)
}

func (s *Service) auditMessage(ctx context.Context, tx *db.Tx, ws, actor, action, incident string) error {
	if err := s.changed(ctx, tx, ws); err != nil {
		return err
	}
	return access.Audit(ctx, tx, access.Entry{
		Actor: actor, Action: "status." + action, WorkspaceID: &ws, TargetType: "incident", TargetID: incident,
	})
}

// Purge deletes the pages and messages of a purged workspace; its addresses are free again (S21-RET-1).
func (s *Service) Purge(ctx context.Context, ws string) error {
	return s.db.WriteLow(ctx, func(tx *db.Tx) error { return purge(ctx, tx, ws, tx.Now().UnixMilli()) })
}
