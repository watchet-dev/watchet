package sftp

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/watchet-dev/watchet/internal/clock"
)

const (
	extensionFsync   = "fsync@openssh.com"
	extensionStatVFS = "statvfs@openssh.com"
)

// maxWaiting bounds the requests a server leaves without an answer (S19-SSH-5).
const maxWaiting = 16384

// limits are how long a client waits; tests shorten them.
type limits struct{ answer, idle, look time.Duration }

var defaultLimits = limits{answer: time.Minute, idle: time.Minute, look: 5 * time.Second}

type answer struct {
	kind byte
	decoder
}

// Client is one SFTP session. Its methods may be called at the same time: their requests share the connection
// (S19-CON-2). It closes itself after a minute without requests and open files.
type Client struct {
	conn    ssh.Conn
	channel ssh.Channel
	limits  limits
	send    chan []byte
	dead    chan struct{}

	fsync, statvfs bool

	mu      sync.Mutex
	err     error
	next    uint32
	waiting map[uint32]*request
	open    int
	used    time.Time
}

type request struct {
	id    uint32
	kind  byte
	since time.Time
	reply chan answer
}

// Connect signs in to a server and starts an SFTP session.
func Connect(ctx context.Context, cfg Config, dial Dial) (*Client, error) {
	return connectWith(ctx, cfg, dial, defaultLimits)
}

func connectWith(ctx context.Context, cfg Config, dial Dial, wait limits) (*Client, error) {
	conn, channels, requests, err := signInPinned(ctx, cfg, dial)
	if err != nil {
		return nil, err
	}
	go ssh.DiscardRequests(requests)
	go func() {
		for channel := range channels {
			_ = channel.Reject(ssh.Prohibited, "")
		}
	}()
	c := &Client{
		conn: conn, limits: wait, send: make(chan []byte), dead: make(chan struct{}),
		waiting: map[uint32]*request{}, used: clock.Real().Now(),
	}
	// The session starts under the caller's context and the answer limit; both end it by closing the connection.
	ctx, cancel := clock.WithTimeout(ctx, clock.Real(), wait.answer)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	err = c.startSession()
	if !stop() && err == nil {
		err = &ConnError{ctx.Err()}
	}
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, &ConnError{ctx.Err()}
		}
		return nil, err
	}
	go c.write()
	go c.read()
	go c.watch()
	return c, nil
}

func (c *Client) startSession() error {
	channel, requests, err := c.conn.OpenChannel("session", nil)
	var refused *ssh.OpenChannelError
	if errors.As(err, &refused) {
		return ErrNoSFTP
	}
	if err != nil {
		return &ConnError{errClosed}
	}
	go ssh.DiscardRequests(requests)
	go func() { _, _ = io.Copy(io.Discard, channel.Stderr()) }()
	c.channel = channel
	ok, err := channel.SendRequest("subsystem", true, ssh.Marshal(struct{ Name string }{"sftp"}))
	if err != nil || !ok {
		return ErrNoSFTP
	}
	if _, err := channel.Write([]byte{0, 0, 0, 5, packetInit, 0, 0, 0, 3}); err != nil {
		return ErrNoSFTP
	}
	packet, err := readPacket(channel)
	if err != nil || packet[0] != packetVersion {
		return ErrNoSFTP
	}
	hello := decoder{data: packet[1:]}
	if hello.u32() < 3 {
		return ErrNoSFTP
	}
	for len(hello.data) > 0 && !hello.bad {
		switch name := string(hello.bytes()); name {
		case extensionFsync:
			c.fsync = string(hello.bytes()) == "1"
		case extensionStatVFS:
			c.statvfs = string(hello.bytes()) == "2"
		default:
			hello.bytes()
		}
	}
	if hello.bad {
		return ErrNoSFTP
	}
	return nil
}

// readPacket reads one packet without its length; it holds at least its kind.
func readPacket(r io.Reader) ([]byte, error) {
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(size[:])
	if n < 1 || n > maxPacket {
		return nil, errMalformed
	}
	packet := make([]byte, n)
	_, err := io.ReadFull(r, packet)
	return packet, err
}

// Use reports whether the session can still take requests and restarts its idle time, so that the caller has the whole
// limit to send one.
func (c *Client) Use() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.used = clock.Real().Now()
	return c.err == nil
}

// Ended is closed when the session ends.
func (c *Client) Ended() <-chan struct{} { return c.dead }

// Close ends the session; requests that wait fail.
func (c *Client) Close() { c.fail(&ConnError{errClosed}) }

func (c *Client) fail(err error) {
	c.mu.Lock()
	first := c.end(err)
	c.mu.Unlock()
	if first {
		_ = c.conn.Close()
	}
}

// end marks the session as ended, under the lock. The caller that ended it closes the connection after the lock.
func (c *Client) end(err error) (first bool) {
	if c.err != nil {
		return false
	}
	c.err = err
	close(c.dead)
	return true
}

func (c *Client) failure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Client) write() {
	for {
		select {
		case packet := <-c.send:
			if _, err := c.channel.Write(packet); err != nil {
				c.fail(&ConnError{lost(err)})
				return
			}
		case <-c.dead:
			return
		}
	}
}

// lost keeps the cause of a broken connection only when it is the hub's own: an egress refusal or a network error.
// The library's errors can carry the server's text (S19-SSH-6).
func lost(err error) error {
	var network net.Error
	if err == nil || errors.Is(err, io.EOF) || !errors.As(err, &network) && strings.Contains(err.Error(), "ssh: ") {
		return errClosed
	}
	return err
}

func (c *Client) read() {
	for {
		packet, err := readPacket(c.channel)
		if err != nil {
			c.fail(&ConnError{lost(err)})
			return
		}
		body := decoder{data: packet[1:]}
		id := body.u32()
		c.mu.Lock()
		r := c.waiting[id]
		delete(c.waiting, id)
		c.used = clock.Real().Now()
		c.mu.Unlock()
		// Answers to reads wait in memory until they are used, up to a window of them for a file.
		if body.bad || r == nil || r.kind == packetRead && len(packet) > maxReadAnswer {
			c.fail(&ConnError{errMalformed})
			return
		}
		r.reply <- answer{kind: packet[0], decoder: body}
	}
}

// watch ends a session whose server left a request without an answer, or that nobody uses.
func (c *Client) watch() {
	ticker := clock.Real().NewTicker(c.limits.look)
	defer ticker.Stop()
	for {
		select {
		case <-c.dead:
			return
		case <-ticker.C():
		}
		now := clock.Real().Now()
		c.mu.Lock()
		late := false
		for _, r := range c.waiting {
			late = late || now.Sub(r.since) > c.limits.answer
		}
		idle := len(c.waiting) == 0 && c.open == 0 && now.Sub(c.used) > c.limits.idle
		// The end is marked under the same lock, so that no request starts in between.
		ended := false
		switch {
		case late:
			ended = c.end(&ConnError{errNoAnswer})
		case idle:
			ended = c.end(&ConnError{errClosed})
		}
		c.mu.Unlock()
		if ended {
			_ = c.conn.Close()
		}
	}
}

// start sends a request; its answer is read with wait.
func (c *Client) start(ctx context.Context, kind byte, body []byte) (*request, error) {
	r := &request{kind: kind, since: clock.Real().Now(), reply: make(chan answer, 1)}
	c.mu.Lock()
	if c.err != nil {
		defer c.mu.Unlock()
		return nil, c.err
	}
	if len(c.waiting) >= maxWaiting {
		c.mu.Unlock()
		c.fail(&ConnError{errNoAnswer})
		return nil, c.failure()
	}
	c.next++
	r.id = c.next
	c.waiting[r.id] = r
	c.used = r.since
	c.mu.Unlock()
	packet := make([]byte, 0, 9+len(body))
	packet = binary.BigEndian.AppendUint32(packet, uint32(5+len(body))) // #nosec G115 -- A body is a path or a 32 KiB chunk.
	packet = append(packet, kind)
	packet = binary.BigEndian.AppendUint32(packet, r.id)
	packet = append(packet, body...)
	select {
	case c.send <- packet:
		return r, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.waiting, r.id)
		c.mu.Unlock()
		return nil, ctx.Err()
	case <-c.dead:
		return nil, c.failure()
	}
}

func (c *Client) wait(ctx context.Context, r *request) (answer, error) {
	select {
	case a := <-r.reply:
		return a, nil
	case <-ctx.Done():
		return answer{}, ctx.Err()
	case <-c.dead:
		return answer{}, c.failure()
	}
}

func (c *Client) call(ctx context.Context, kind byte, body []byte) (answer, error) {
	r, err := c.start(ctx, kind, body)
	if err != nil {
		return answer{}, err
	}
	return c.wait(ctx, r)
}

// expect checks an answer's kind. A status in its place is the server's refusal.
func (c *Client) expect(a answer, kind byte) (answer, error) {
	if a.kind == packetStatus && kind != packetStatus {
		if code := a.u32(); !a.bad && code != statusOK {
			return a, statusError(code)
		}
	}
	if a.kind != kind || a.bad {
		return a, c.malformed()
	}
	return a, nil
}

func (c *Client) malformed() error {
	err := &ConnError{errMalformed}
	c.fail(err)
	return err
}

// done waits for a request answered with a status alone.
func (c *Client) done(ctx context.Context, r *request) error {
	a, err := c.wait(ctx, r)
	if err != nil {
		return err
	}
	if a, err = c.expect(a, packetStatus); err != nil {
		return err
	}
	code := a.u32()
	if a.bad {
		return c.malformed()
	}
	return statusError(code)
}

func (c *Client) do(ctx context.Context, kind byte, body []byte) error {
	r, err := c.start(ctx, kind, body)
	if err != nil {
		return err
	}
	return c.done(ctx, r)
}

// openHandle opens a file or a folder. A handle whose caller left before the answer came is closed.
func (c *Client) openHandle(ctx context.Context, kind byte, body []byte) (string, error) {
	r, err := c.start(ctx, kind, body)
	if err != nil {
		return "", err
	}
	a, err := c.wait(ctx, r)
	if err != nil {
		if ctx.Err() != nil {
			go c.closeLate(context.WithoutCancel(ctx), r)
		}
		return "", err
	}
	if a, err = c.expect(a, packetHandle); err != nil {
		return "", err
	}
	handle := a.bytes()
	if a.bad || len(handle) > maxHandle {
		return "", c.malformed()
	}
	c.mu.Lock()
	c.open++
	c.mu.Unlock()
	return string(handle), nil
}

func (c *Client) closeLate(ctx context.Context, r *request) {
	select {
	case a := <-r.reply:
		if a.kind == packetHandle {
			if handle := a.bytes(); !a.bad {
				_ = c.do(ctx, packetClose, (&encoder{}).bytes(handle).data)
			}
		}
	case <-c.dead:
	}
}

// closeHandle closes a handle also for a caller whose context ended.
func (c *Client) closeHandle(ctx context.Context, handle string) error {
	c.mu.Lock()
	c.open--
	c.used = clock.Real().Now()
	c.mu.Unlock()
	body := (&encoder{}).text(handle).data
	if ctx.Err() != nil {
		// Nobody waits for the server any more (S19-SSH-5).
		go func(ctx context.Context) { _, _ = c.start(ctx, packetClose, body) }(context.WithoutCancel(ctx))
		return ctx.Err()
	}
	r, err := c.start(ctx, packetClose, body)
	if err != nil {
		return err
	}
	return c.done(ctx, r)
}
