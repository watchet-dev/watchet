package access

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/watchet-dev/watchet/internal/hub/db"
)

// Entry describes one audit action. Meta is a typed struct for that action.
type Entry struct {
	Actor, Action, TargetType, TargetID string
	WorkspaceID                         *string
	Meta                                any
}

// Audit appends one audit entry using the caller's transaction.
func Audit(ctx context.Context, tx *db.Tx, entry Entry) error {
	var meta []byte
	if entry.Meta != nil {
		if reflect.TypeOf(entry.Meta).Kind() != reflect.Struct {
			return errors.New("audit meta must be a typed struct")
		}
		var err error
		meta, err = json.Marshal(entry.Meta)
		if err != nil {
			return err
		}
	}
	if entry.Actor == "" {
		user, ok := UserFrom(ctx)
		if !ok {
			return errors.New("audit entry requires an actor")
		}
		entry.Actor = user.ID
	}
	data, _ := ctx.Value(requestKey{}).(requestData)
	name := ""
	if token := TokenFrom(ctx); token != nil {
		name = token.Name
	}
	_, err := InsertAudit(ctx, tx, NewAuditEntry{
		Actor: entry.Actor, Token: name, IP: data.ip, WorkspaceID: entry.WorkspaceID, Action: entry.Action,
		TargetType: entry.TargetType, TargetID: entry.TargetID, Meta: string(meta),
	})
	return err
}
