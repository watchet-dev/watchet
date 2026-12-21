package probe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/egress"
)

// The errors of a ping check the hub cannot run (S11-PNG-3): no unprivileged ICMP sockets, or none for IPv6.
const (
	PingUnavailable     = "ping: not available on this hub"
	PingIPv6Unavailable = "ping: IPv6 not available on this hub"
)

// AddressesUnknown is the error of a check the hub refused only because it does not know its own addresses
// (S1-EGR-8).
const AddressesUnknown = "egress: hub addresses unknown"

// Unavailable reports whether a result's error says the hub could not make the check, whatever the target's
// state; such a result is stored uncounted.
func Unavailable(text string) bool {
	return text == PingUnavailable || text == PingIPv6Unavailable || text == AddressesUnknown
}

const (
	connectFailed = "connect: failed"
	pingFailed    = "ping: failed"
	pingNoReply   = "ping: no reply"
	pingCount     = 3
	// pingQuiet ends a check this long after its last request once one reply came.
	pingQuiet     = time.Second
	pingReadLimit = 1500
	pingDatagrams = 64
	// connectMinimum is the shortest share of the timeout one address of several gets, as in net.Dialer.
	connectMinimum = 2 * time.Second
)

// Target is the validated configuration of one TCP or ping check; Port is 0 for ping.
type Target struct {
	WorkspaceID string
	Host        string
	Port        uint16
	Timeout     time.Duration
}

// RawNetwork resolves and reaches targets under a workspace's egress policy (S11-EGR-3, S11-EGR-4).
type RawNetwork interface {
	ResolveWorkspace(ctx context.Context, workspaceID, host string) ([]netip.Addr, error)
	DialWorkspaceAddr(ctx context.Context, workspaceID string, addr netip.AddrPort) (net.Conn, error)
	DialPing(ctx context.Context, workspaceID string, addr netip.Addr) (*net.UDPConn, error)
}

// TCP runs connect-only checks (S11-TCP-1).
type TCP struct {
	clock clock.Clock
	net   RawNetwork
}

// NewTCP constructs a TCP probe.
func NewTCP(c clock.Clock, n RawNetwork) *TCP { return &TCP{clock: c, net: n} }

// Check connects to each resolved address in turn within the timeout, sends and reads nothing, and closes the
// first connection at once.
func (p *TCP) Check(ctx context.Context, r Target) Result {
	start := p.clock.Now()
	result := Result{StartMS: start.UnixMilli()}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	addrs, err := p.net.ResolveWorkspace(ctx, r.WorkspaceID, r.Host)
	for i := range addrs {
		if err != nil && (ctx.Err() != nil || errors.Is(err, egress.ErrNotAllowed) || errors.Is(err, egress.ErrAddressesUnknown)) {
			break
		}
		attempt, stop := connectShare(ctx, len(addrs)-i)
		var conn net.Conn
		conn, err = p.net.DialWorkspaceAddr(attempt, r.WorkspaceID, netip.AddrPortFrom(addrs[i], r.Port))
		stop()
		if err == nil {
			result.LatencyMS, result.OK = latencySince(p.clock, start), true
			_ = conn.Close()
			return result
		}
	}
	result.LatencyMS, result.Error = latencySince(p.clock, start), rawError(ctx, err, connectFailed)
	return result
}

// connectShare gives one of the remaining addresses its part of the time left, at least connectMinimum.
func connectShare(ctx context.Context, remaining int) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok || remaining <= 1 {
		return context.WithCancel(ctx)
	}
	left := deadline.Sub(clock.Real().Now())
	return context.WithTimeout(ctx, max(left/time.Duration(remaining), min(left, connectMinimum)))
}

// Ping runs ICMP echo checks over unprivileged datagram sockets (S11-PNG-1).
type Ping struct {
	clock clock.Clock
	net   RawNetwork
}

// NewPing constructs a ping probe.
func NewPing(c clock.Clock, n RawNetwork) *Ping { return &Ping{clock: c, net: n} }

// Check pings the first resolved address and moves to the next only when it cannot be reached at all.
func (p *Ping) Check(ctx context.Context, r Target) Result {
	start := p.clock.Now()
	result := Result{StartMS: start.UnixMilli()}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	addrs, err := p.net.ResolveWorkspace(ctx, r.WorkspaceID, r.Host)
	var rtts []time.Duration
	for _, addr := range addrs {
		if rtts, err = p.exchange(ctx, r, addr); err == nil || !unreachable(err) || ctx.Err() != nil {
			break
		}
	}
	result.LatencyMS = latencySince(p.clock, start)
	switch {
	case errors.Is(err, egress.ErrPingUnavailable):
		result.Error = PingUnavailable
	case errors.Is(err, egress.ErrPingIPv6Unavailable):
		result.Error = PingIPv6Unavailable
	case err != nil:
		result.Error = rawError(ctx, err, pingFailed)
	case len(rtts) == 0:
		result.Error = pingNoReply
	default:
		var sum time.Duration
		for _, rtt := range rtts {
			sum += rtt
		}
		result.OK, result.LatencyMS = true, (sum / time.Duration(len(rtts))).Milliseconds()
	}
	return result
}

// exchange sends the echo requests to one address and returns the round trips of the matching replies. Round
// trips and socket deadlines use real time whatever the probe's clock, as the kernel does.
func (p *Ping) exchange(ctx context.Context, r Target, addr netip.Addr) ([]time.Duration, error) {
	conn, err := p.net.DialPing(ctx, r.WorkspaceID, addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		return nil, errors.New("ping: socket without a local address")
	}
	first := firstSequence()
	e := echoExchange{
		conn: conn, addr: addr, id: local.AddrPort().Port(), first: first, next: first,
		gap: min(500*time.Millisecond, r.Timeout/3),
	}
	e.deadline, _ = ctx.Deadline()
	return e.run(ctx)
}

type echoExchange struct {
	conn     *net.UDPConn
	addr     netip.Addr
	id       uint16
	first    uint16
	next     uint16
	gap      time.Duration
	deadline time.Time
	sent     []time.Time
	answered [pingCount]bool
	rtts     []time.Duration
}

func (e *echoExchange) run(ctx context.Context) ([]time.Duration, error) {
	wall := clock.Real()
	buf := make([]byte, pingReadLimit)
	sendAt := wall.Now()
	for datagrams := 0; datagrams < pingDatagrams && ctx.Err() == nil; {
		now := wall.Now()
		if len(e.sent) < pingCount && !now.Before(sendAt) {
			if _, err := e.conn.Write(echoRequest(e.addr.Is6(), e.id, e.next)); err != nil {
				return e.rtts, e.failure(err)
			}
			e.sent, e.next, sendAt = append(e.sent, now), e.next+1, now.Add(e.gap)
			continue
		}
		wait := e.finish()
		if len(e.sent) < pingCount {
			wait = minTime(wait, sendAt)
		} else if len(e.rtts) == pingCount || !now.Before(wait) {
			break
		}
		if err := e.conn.SetReadDeadline(wait); err != nil {
			return e.rtts, err
		}
		n, from, err := e.conn.ReadFromUDPAddrPort(buf)
		var netErr net.Error
		switch {
		case errors.As(err, &netErr) && netErr.Timeout():
			continue
		case err != nil:
			return e.rtts, e.failure(err)
		}
		datagrams++
		e.match(buf[:n], from.Addr(), wall.Now())
	}
	return e.rtts, nil
}

// finish is when the check ends once every request is out: the deadline, or pingQuiet after the last request
// when a reply came.
func (e *echoExchange) finish() time.Time {
	if len(e.rtts) == 0 || len(e.sent) == 0 {
		return e.deadline
	}
	return minTime(e.deadline, e.sent[len(e.sent)-1].Add(pingQuiet))
}

// match records a reply from the target with the socket's identifier and an unanswered sequence number of this
// check; anything else is ignored (S11-PNG-2).
func (e *echoExchange) match(msg []byte, from netip.Addr, at time.Time) {
	id, seq, ok := parseEchoReply(e.addr.Is6(), msg)
	if !ok || id != e.id || from.Unmap().WithZone("") != e.addr {
		return
	}
	index := int(seq - e.first)
	if index >= len(e.sent) || e.answered[index] {
		return
	}
	e.answered[index] = true
	e.rtts = append(e.rtts, at.Sub(e.sent[index]))
}

// failure keeps the replies already counted: an error after one only ends the check.
func (e *echoExchange) failure(err error) error {
	if len(e.rtts) != 0 {
		return nil
	}
	return err
}

// firstSequence starts each check at a random sequence number, so a late reply to an earlier socket that had
// the same identifier does not match.
func firstSequence() uint16 {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return binary.BigEndian.Uint16(b[:])
}

func latencySince(c clock.Clock, start time.Time) int64 {
	return max(0, c.Now().Sub(start).Milliseconds())
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
