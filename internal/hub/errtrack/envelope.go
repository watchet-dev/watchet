package errtrack

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

const (
	headerLimit = 64 << 10
	// itemHeaderLimit is far above what SDKs send: a request may hold 100 item headers, and parsing them costs no event.
	itemHeaderLimit = 8 << 10
	itemLimit       = 1 << 20
	envelopeItems   = 100
	envelopeEvents  = 10
)

var errInvalidEnvelope = errors.New("invalid envelope")

type parsedEnvelope struct {
	id                string
	accepted, skipped int64
	drops             dropCounts
}

func parseEnvelope(body io.Reader, allowEvent func() bool, process func([]byte, string) string) (parsedEnvelope, error) {
	b := bufio.NewReader(body)
	var result parsedEnvelope
	var headerBuffer, payloadBuffer []byte
	line, large, err := limitedLine(b, &headerBuffer, headerLimit, true)
	if err != nil {
		return result, err
	}
	if large || !objectJSON(line) {
		return result, errInvalidEnvelope
	}
	result.id = payloadID(line)

	itemCount, eventCount := 0, 0
	for itemCount < envelopeItems {
		line, large, err = limitedLine(b, &headerBuffer, itemHeaderLimit, true)
		if err != nil {
			return result, err
		}
		if large {
			result.drops.invalid++
			break
		}
		if len(line) == 0 {
			if _, err = b.Peek(1); errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return result, err
			}
			continue
		}
		h, ok := parseItemHeader(line)
		if !ok {
			result.drops.invalid++
			break
		}
		itemCount++
		keep := h.kind == "event"
		if keep {
			eventCount++
		}
		wantPayload := keep && eventCount <= envelopeEvents
		payload, tooBig, badSep, err := itemPayload(b, &payloadBuffer, h.length, wantPayload)
		if err != nil {
			return result, err
		}
		if badSep {
			result.drops.invalid++
			break
		}
		switch {
		case !keep:
			result.skipped++
		case eventCount > envelopeEvents:
			result.drops.invalid++
		case !allowEvent():
			result.drops.rate++
		case tooBig:
			result.drops.size++
		case !objectJSON(payload):
			result.drops.invalid++
		default:
			var fallbackID string
			if eventCount == 1 {
				fallbackID = result.id
			}
			id := process(payload, fallbackID)
			if result.id == "" && eventCount == 1 {
				result.id = id
			}
			result.accepted++
		}
	}
	_, err = io.Copy(io.Discard, b)
	return result, err
}

type itemHeader struct {
	kind   string
	length int64
}

func parseItemHeader(b []byte) (itemHeader, bool) {
	var h struct {
		Type   *string
		Length json.RawMessage
	}
	result := itemHeader{length: -1}
	if json.Unmarshal(b, &h) != nil || h.Type == nil {
		return result, false
	}
	result.kind = *h.Type
	if len(h.Length) > 0 {
		if bytes.Equal(h.Length, []byte("null")) || json.Unmarshal(h.Length, &result.length) != nil || result.length < 0 {
			return result, false
		}
	}
	return result, true
}

func itemPayload(b *bufio.Reader, scratch *[]byte, length int64, keep bool) (payload []byte, large, badSeparator bool, err error) {
	if length < 0 {
		payload, large, err = limitedLine(b, scratch, itemLimit, keep)
		return payload, large, false, err
	}
	large = length > itemLimit
	if large || !keep {
		_, err = io.CopyN(io.Discard, b, length)
	} else if length > 0 {
		if *scratch == nil {
			*scratch = make([]byte, itemLimit)
		}
		payload = (*scratch)[:int(length)]
		_, err = io.ReadFull(b, payload)
	}
	if err != nil {
		return nil, large, false, err
	}
	next, err := b.ReadByte()
	if errors.Is(err, io.EOF) {
		return payload, large, false, nil
	}
	return payload, large, next != '\n', err
}

// limitedLine reads through the line terminator (or EOF) while holding at most limit bytes.
func limitedLine(b *bufio.Reader, scratch *[]byte, limit int, keep bool) ([]byte, bool, error) {
	part, err := b.ReadSlice('\n')
	if !errors.Is(err, bufio.ErrBufferFull) {
		part = bytes.TrimSuffix(part, []byte{'\n'})
		if !errors.Is(err, io.EOF) && err != nil {
			return nil, false, err
		}
		if len(part) > limit {
			return nil, true, nil
		}
		if !keep {
			return nil, false, nil
		}
		return part, false, nil
	}
	total := 0
	for {
		part = bytes.TrimSuffix(part, []byte{'\n'})
		previous := total
		total += len(part)
		if keep && total <= limit {
			if *scratch == nil {
				*scratch = make([]byte, limit)
			}
			copy((*scratch)[previous:total], part)
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			break
		}
		part, err = b.ReadSlice('\n')
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	if total > limit {
		return nil, true, nil
	}
	if !keep {
		return nil, false, nil
	}
	return (*scratch)[:total], false, nil
}

func parseStore(r io.Reader, process func([]byte, string) string) (parsedEnvelope, error) {
	var result parsedEnvelope
	buf := make([]byte, itemLimit+1)
	n, err := io.ReadFull(r, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return result, err
	}
	if n > itemLimit {
		return result, &http.MaxBytesError{Limit: itemLimit}
	}
	if !objectJSON(buf[:n]) {
		return result, errInvalidEnvelope
	}
	result.id = process(buf[:n], "")
	result.accepted = 1
	return result, nil
}

func objectJSON(b []byte) bool {
	b = bytes.TrimSpace(b)
	return len(b) > 0 && b[0] == '{' && json.Valid(b)
}

func payloadID(b []byte) string {
	var header struct {
		ID json.RawMessage `json:"event_id"`
	}
	if json.Unmarshal(b, &header) != nil {
		return ""
	}
	var s string
	if json.Unmarshal(header.ID, &s) != nil {
		return ""
	}
	return normalizeID(s)
}

func normalizeID(s string) string {
	if len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-' {
		s = strings.ReplaceAll(s, "-", "")
	}
	if len(s) != 32 {
		return ""
	}
	var v [16]byte
	if _, err := hex.Decode(v[:], []byte(s)); err != nil {
		return ""
	}
	return strings.ToLower(s)
}
