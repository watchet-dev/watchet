// Package proto defines the shared agent link protocol.
package proto

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	Current    = 1
	MaxFrame   = 1 << 20
	MaxMessage = 512 << 10
)

const (
	CloseUnsupported = 4001
	CloseHello       = 4002
	CloseRevoked     = 4003
	CloseDeleted     = 4005
	CloseReplaced    = 4009
)

const (
	CodeBadMessage         = "bad_message"
	CodeUnsupportedVersion = "unsupported_version"
	CodeUnauthorized       = "unauthorized"
	CodeBusy               = "busy"
	CodeUnknownCommand     = "unknown_command"
	CodeBadArgs            = "bad_args"
	CodeTimeout            = "timeout"
	CodeInternal           = "internal"
)

var (
	ErrTooLarge   = errors.New("message too large")
	ErrBadMessage = errors.New("bad message")
	typePattern   = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
)

type Envelope struct {
	V    int             `json:"v"`
	Type string          `json:"type"`
	ID   string          `json:"id"`
	Re   *string         `json:"re"`
	TS   int64           `json:"ts"`
	Data json.RawMessage `json:"data"`
}

func Encode(e Envelope) ([]byte, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxMessage {
		return nil, ErrTooLarge
	}
	return b, nil
}

func Decode(frame []byte) (Envelope, error) {
	var e Envelope
	if !json.Valid(frame) || json.Unmarshal(frame, &e) != nil {
		return Envelope{}, fmt.Errorf("%w: invalid envelope JSON", ErrBadMessage)
	}
	switch {
	case e.V < 1:
		return Envelope{}, fmt.Errorf("%w: invalid version", ErrBadMessage)
	case !typePattern.MatchString(e.Type):
		return Envelope{}, fmt.Errorf("%w: invalid type", ErrBadMessage)
	case !validID(e.ID) || e.Re != nil && !validID(*e.Re):
		return Envelope{}, fmt.Errorf("%w: invalid id", ErrBadMessage)
	case !IsObject(e.Data):
		return Envelope{}, fmt.Errorf("%w: data must be an object", ErrBadMessage)
	}
	if _, err := Encode(e); err != nil {
		return Envelope{}, fmt.Errorf("%w: envelope exceeds message limit", ErrBadMessage)
	}
	return e, nil
}

// IsObject reports whether data is a complete JSON object.
func IsObject(data []byte) bool {
	b := bytes.TrimSpace(data)
	return len(b) > 0 && b[0] == '{' && json.Valid(b)
}

func validID(id string) bool {
	if len(id) != 26 || id[0] < '0' || id[0] > '7' {
		return false
	}
	for i := 1; i < len(id); i++ {
		ch := id[i]
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", rune(ch)) {
			return false
		}
	}
	return true
}

func Negotiate(agentMin, agentMax int) (int, bool) {
	highest := min(agentMax, Current)
	if highest < max(agentMin, 1, Current-1) {
		return 0, false
	}
	return highest, true
}

type Direction int

const (
	AgentToHub Direction = iota + 1
	HubToAgent
	Both
)

func DirectionOf(msgType string) (Direction, bool) {
	switch msgType {
	case "hello", "command_ack", "command_progress", "command_result", "report":
		return AgentToHub, true
	case "welcome", "config", "command":
		return HubToAgent, true
	case "ack", "error":
		return Both, true
	default:
		return 0, false
	}
}
