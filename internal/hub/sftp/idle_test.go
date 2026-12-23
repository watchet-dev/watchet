package sftp

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/watchet-dev/watchet/internal/hub/sftp/sftptest"
)

// quickLook makes the session look for idleness all the time, with the idle limit of the hub.
var quickLook = limits{answer: time.Minute, idle: time.Minute, look: time.Millisecond}

// forget makes the last use of a session older than any limit.
func (c *Client) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.used = time.Time{}
}

// slowContext holds up whoever asks whether it ended, long enough for the session to look for idleness.
type slowContext struct{ context.Context }

func (c slowContext) Err() error {
	time.Sleep(50 * quickLook.look)
	return c.Context.Err()
}

// A file that stayed open without requests for longer than the idle limit is closed before the session is.
func TestS19_CON_2_ClosingAFileUsesTheSession(t *testing.T) {
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword})
	if err := os.WriteFile(filepath.Join(s.Dir, "f"), []byte("body"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := connectWith(t.Context(), config(s), dialer(s), quickLook)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	f, err := c.Open(t.Context(), "f", whole)
	if err != nil {
		t.Fatal(err)
	}
	c.forget()
	if err := c.closeHandle(slowContext{t.Context()}, f.handle); err != nil {
		t.Fatal(err)
	}
}

type quietConn struct{ ssh.Conn }

func (quietConn) Close() error { return nil }

// spin waits without giving up the processor: a sleep would be far longer than the moment the test aims at.
func spin(d time.Duration) {
	start := time.Now()
	for now := start; now.Sub(start) < d; {
		now = time.Now()
	}
}

// A session taken for a request does not end as idle, also when it was about to.
func TestS19_CON_2_SessionInUseIsNotIdle(t *testing.T) {
	const sessions = 200
	taken, ended := 0, 0
	for range sessions {
		c := &Client{
			conn: quietConn{}, dead: make(chan struct{}), waiting: map[uint32]*request{},
			limits: limits{answer: time.Minute, idle: time.Minute, look: 20 * time.Microsecond},
		}
		go c.watch()
		for c.failure() == nil {
			c.forget()
			spin(time.Microsecond)
			if !c.Use() {
				break
			}
			taken++
			if spin(3 * time.Microsecond); c.failure() != nil {
				ended++
			}
		}
	}
	if taken == 0 || ended > 0 {
		t.Fatalf("%d of %d sessions ended while in use", ended, sessions)
	}
}
