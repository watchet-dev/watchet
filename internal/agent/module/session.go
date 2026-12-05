package module

import "context"

type sessionKey struct{}

// ForSession pins a Request to the session that owns its payload.
func ForSession(ctx context.Context, seq uint64) context.Context {
	return context.WithValue(ctx, sessionKey{}, seq)
}

// SessionFromContext reports a Request's required session or zero for any session.
func SessionFromContext(ctx context.Context) uint64 {
	seq, _ := ctx.Value(sessionKey{}).(uint64)
	return seq
}
