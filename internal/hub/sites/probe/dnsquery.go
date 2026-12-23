package probe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/egress"
)

const (
	// dnsUDPSize is the answer size offered over UDP: it fits one packet on almost every path.
	dnsUDPSize = 1232
	// dnsDatagrams ends an attempt whose server floods it with something else than the answer.
	dnsDatagrams = 64
	dnsReadLimit = 4096
	dnsMaxChain  = 16
)

var (
	// errForeign marks a message that is not the answer to the query (S22-QRY-3).
	errForeign   = errors.New("dns: not an answer to this query")
	errTruncated = errors.New("dns: truncated answer")
)

type dnsQuery struct {
	id      uint16
	name    string
	kind    string
	message []byte
	// public refuses an answer whose aliases lead to another name (S22-VAL-6); nil accepts all.
	public func(name string) bool
}

func newDNSQuery(name, kind string) (dnsQuery, error) {
	var id [2]byte
	_, _ = rand.Read(id[:])
	q := dnsQuery{id: binary.BigEndian.Uint16(id[:]), name: name, kind: kind}
	fqdn, err := dnsmessage.NewName(name + ".")
	if err != nil {
		return dnsQuery{}, err
	}
	// Two bytes in front hold the length a query over TCP starts with.
	b := dnsmessage.NewBuilder(make([]byte, 2, 512), dnsmessage.Header{ID: q.id, RecursionDesired: true})
	var edns dnsmessage.ResourceHeader
	err = errors.Join(
		b.StartQuestions(),
		b.Question(dnsmessage.Question{Name: fqdn, Type: recordTypes[kind], Class: dnsmessage.ClassINET}),
		b.StartAdditionals(),
		edns.SetEDNS0(dnsUDPSize, dnsmessage.RCodeSuccess, false),
		b.OPTResource(edns, dnsmessage.OPTResource{}),
	)
	if err != nil {
		return dnsQuery{}, err
	}
	if q.message, err = b.Finish(); err != nil {
		return dnsQuery{}, err
	}
	binary.BigEndian.PutUint16(q.message, uint16(len(q.message)-2)) // #nosec G115 -- A name has at most 255 bytes.
	return q, nil
}

// ask sends the query over UDP and, when the answer does not fit, again over TCP.
func (q dnsQuery) ask(ctx context.Context, dial dialDNS, server string) ([]string, error) {
	records, err := q.exchange(ctx, dial, "udp", server)
	if !errors.Is(err, errTruncated) {
		return records, err
	}
	if records, err = q.exchange(ctx, dial, "tcp", server); errors.Is(err, errTruncated) || errors.Is(err, errForeign) {
		return nil, dnsFailed
	}
	return records, err
}

func (q dnsQuery) exchange(ctx context.Context, dial dialDNS, network, server string) ([]string, error) {
	conn, err := dial(ctx, network, server)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return nil, err
		}
	}
	defer context.AfterFunc(ctx, func() { _ = conn.SetDeadline(clock.Real().Now().Add(-time.Second)) })()
	if network == "tcp" {
		return q.stream(conn)
	}
	if _, err := conn.Write(q.message[2:]); err != nil {
		return nil, err
	}
	buf := make([]byte, dnsReadLimit)
	for range dnsDatagrams {
		n, err := conn.Read(buf)
		if err != nil {
			return nil, err
		}
		if records, err := q.parse(buf[:n]); !errors.Is(err, errForeign) {
			return records, err
		}
	}
	return nil, dnsFailed
}

func (q dnsQuery) stream(conn net.Conn) ([]string, error) {
	if _, err := conn.Write(q.message); err != nil {
		return nil, err
	}
	var size [2]byte
	if _, err := io.ReadFull(conn, size[:]); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.BigEndian.Uint16(size[:]))
	if _, err := io.ReadFull(conn, msg); err != nil {
		return nil, err
	}
	return q.parse(msg)
}

// parse returns the records of an answer, sorted and without repeats. errForeign and errTruncated ask for another
// message; a dnsError is the server's own failure.
func (q dnsQuery) parse(msg []byte) ([]string, error) {
	var p dnsmessage.Parser
	h, err := p.Start(msg)
	if err != nil || h.ID != q.id || !h.Response {
		return nil, errForeign
	}
	questions, err := p.AllQuestions()
	failed := h.RCode != dnsmessage.RCodeSuccess && h.RCode != dnsmessage.RCodeNameError
	// Some servers leave the question out of an error.
	if err != nil || len(questions) != 1 && (len(questions) != 0 || !failed) ||
		len(questions) == 1 && !q.asked(questions[0]) {
		return nil, errForeign
	}
	switch {
	case h.Truncated:
		return nil, errTruncated
	case h.RCode == dnsmessage.RCodeRefused:
		return nil, dnsRefused
	case failed:
		return nil, dnsFailed
	}
	owned, aliases, err := q.answers(&p)
	if err != nil {
		return nil, dnsFailed
	}
	names := []string{q.name}
	if q.kind != recordCNAME {
		for len(names) <= dnsMaxChain && aliases[names[len(names)-1]] != "" {
			names = append(names, aliases[names[len(names)-1]])
		}
	}
	var records []string
	for i, name := range names {
		if i > 0 && q.public != nil && !q.public(name) {
			return nil, egress.ErrNotAllowed
		}
		records = append(records, owned[name]...)
	}
	slices.Sort(records)
	records = slices.Compact(records)
	switch {
	case len(records) != 0:
		return records, nil
	case len(names) > 1 && !h.RecursionAvailable:
		return nil, dnsAlias
	case !h.Authoritative && !h.RecursionAvailable:
		return nil, dnsFailed // A referral to other servers.
	}
	return nil, nil
}

func (q dnsQuery) asked(question dnsmessage.Question) bool {
	return question.Type == recordTypes[q.kind] && question.Class == dnsmessage.ClassINET &&
		strings.EqualFold(question.Name.String(), q.name+".")
}

// answers collects the records of the asked type and the aliases of the answer section by their owner.
func (q dnsQuery) answers(p *dnsmessage.Parser) (owned map[string][]string, aliases map[string]string, err error) {
	owned, aliases = make(map[string][]string), make(map[string]string)
	for {
		h, err := p.AnswerHeader()
		if errors.Is(err, dnsmessage.ErrSectionDone) {
			return owned, aliases, nil
		}
		if err != nil {
			return nil, nil, err
		}
		owner := recordName(h.Name)
		switch {
		case h.Class == dnsmessage.ClassINET && h.Type == dnsmessage.TypeCNAME:
			r, err := p.CNAMEResource()
			if err != nil {
				return nil, nil, err
			}
			aliases[owner] = recordName(r.CNAME)
			if q.kind == recordCNAME {
				owned[owner] = append(owned[owner], aliases[owner])
			}
		case h.Class == dnsmessage.ClassINET && h.Type == recordTypes[q.kind]:
			record, err := readRecord(p, q.kind)
			if err != nil {
				return nil, nil, err
			}
			owned[owner] = append(owned[owner], record)
		default:
			if err := p.SkipAnswer(); err != nil {
				return nil, nil, err
			}
		}
	}
}

// readRecord reads the record the parser is at in the canonical form of S22-VAL-3.
func readRecord(p *dnsmessage.Parser, kind string) (string, error) {
	switch kind {
	case recordA:
		r, err := p.AResource()
		return netip.AddrFrom4(r.A).String(), err
	case recordAAAA:
		r, err := p.AAAAResource()
		return netip.AddrFrom16(r.AAAA).String(), err
	case recordNS:
		r, err := p.NSResource()
		return recordName(r.NS), err
	case recordMX:
		r, err := p.MXResource()
		return mxRecord(r.Pref, recordName(r.MX)), err
	case recordTXT:
		r, err := p.TXTResource()
		return textRecord(strings.Join(r.TXT, "")), err
	}
	r, err := p.UnknownResource()
	if err != nil {
		return "", err
	}
	// CAA: flags, the tag's length, the tag and the value (RFC 8659).
	if len(r.Data) < 2 || len(r.Data) < 2+int(r.Data[1]) || !validTag(string(r.Data[2:2+int(r.Data[1])])) {
		return "", dnsFailed
	}
	end := 2 + int(r.Data[1])
	return caaRecord(r.Data[0], string(r.Data[2:end]), string(r.Data[end:])), nil
}
