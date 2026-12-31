package notify

import "context"

type workspaceKey struct{}

func withWorkspace(ctx context.Context, workspaceID *string) context.Context {
	if workspaceID == nil {
		return ctx
	}
	return context.WithValue(ctx, workspaceKey{}, *workspaceID)
}

// Workspace is the workspace of the channel a Send is for; ok is false for a hub channel. Notifiers that open
// connections a workspace chooses use it to apply that workspace's egress policy (S15-CH-3).
func Workspace(ctx context.Context) (id string, ok bool) {
	id, ok = ctx.Value(workspaceKey{}).(string)
	return id, ok
}

type directKey struct{}

// Direct reports whether a Send is the hub's last resort while its database fails (Sender.SendDirect): a notifier must
// not need the database for it.
func Direct(ctx context.Context) bool {
	direct, _ := ctx.Value(directKey{}).(bool)
	return direct
}

// Skip is an error of a send the hub refused by its own rule, such as a daily email limit (S15-LIM-1): the
// delivery is skipped with the error's text, without retries.
type Skip struct{ Code string }

func (e *Skip) Error() string { return e.Code }

// Skipped marks the error for the sender.
func (*Skip) Skipped() bool { return true }

// Note is an error of a send that went out with a remark, such as recipients the mail server refused (S15-MAIL-4): the
// delivery counts as sent and keeps the text.
type Note struct{ Text string }

func (n *Note) Error() string { return n.Text }

// ConfigError is one invalid field of a channel config (S15-CH-1); the API reports it on config.<Field>.
type ConfigError struct{ Field, Code, Message string }

func (e *ConfigError) Error() string { return e.Message }

// Invalid builds a ConfigError with the code "invalid".
func Invalid(field, message string) error {
	return &ConfigError{Field: field, Code: "invalid", Message: message}
}
