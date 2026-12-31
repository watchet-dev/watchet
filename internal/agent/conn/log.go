package conn

import (
	"log/slog"
	"regexp"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/proto"
)

const (
	// steadySession is how long a session lasts before its end counts as a new failure.
	steadySession = 2 * time.Minute
	// repeatFailure is how often the log names a failure that goes on.
	repeatFailure = time.Hour
)

// varying is what differs in every attempt of one failure: the source port of "read tcp 192.0.2.7:51234->192.0.2.1:443"
// and the time in "certificate has expired or is not yet valid: current time 2026-01-02T03:04:05Z is after ...".
var varying = regexp.MustCompile(`:\d+->|current time \S+`)

// failureLog tells the operator why the agent is offline without a line per attempt: a failure is logged when it is
// new, and once an hour while it goes on (S1-AGT-6).
type failureLog struct {
	clock  clock.Clock
	logged map[string]time.Time
	silent bool // the log ends with "connected", nothing newer to correct
}

func (f *failureLog) failed(session time.Duration, code int, err error) {
	message := "cannot connect to the hub"
	switch {
	case code == proto.CloseReplaced:
		message = "another agent connected with this server's token and took over; every machine needs a token of its own"
	case session > 0:
		message = "disconnected from the hub"
	}
	if session >= steadySession {
		clear(f.logged)
	}
	now := f.clock.Now()
	text := message
	if err != nil {
		text += varying.ReplaceAllString(err.Error(), "")
	}
	if last, ok := f.logged[text]; ok && now.Sub(last) < repeatFailure {
		slog.Debug(message, "error", err)
		return
	}
	if f.logged == nil || len(f.logged) >= 32 {
		f.logged = make(map[string]time.Time)
	}
	f.logged[text] = now
	f.silent = false
	slog.Warn(message, "error", err)
}

func (f *failureLog) connected() {
	if !f.silent {
		slog.Info("connected to the hub")
	}
	f.silent = true
}
