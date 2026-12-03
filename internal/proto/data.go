package proto

import (
	"encoding/json"
	"errors"
	"regexp"
	"time"
)

type ProtocolRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type Hello struct {
	AgentVersion string        `json:"agent_version"`
	Protocol     ProtocolRange `json:"protocol"`
	Host         Host          `json:"host"`
	Capabilities []string      `json:"capabilities"`
}
type Host struct {
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Platform string `json:"platform"`
	Kernel   string `json:"kernel"`
	Arch     string `json:"arch"`
	CPUModel string `json:"cpu_model"`
	Cores    int    `json:"cores"`
	MemTotal int64  `json:"mem_total"`
	TZ       string `json:"tz"`
}

var (
	agentVersionPattern = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,32}$`)
	capabilityPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

func (h Hello) Validate() error {
	if !agentVersionPattern.MatchString(h.AgentVersion) {
		return errors.New("invalid agent version")
	}
	if h.Protocol.Min < 1 || h.Protocol.Min > h.Protocol.Max || h.Protocol.Max > 1000 {
		return errors.New("invalid protocol range")
	}
	for _, s := range []string{h.Host.Hostname, h.Host.OS, h.Host.Platform, h.Host.Kernel, h.Host.Arch, h.Host.CPUModel, h.Host.TZ} {
		if len(s) > 128 {
			return errors.New("host field too long")
		}
	}
	if h.Host.Cores < 0 || h.Host.Cores > 4096 || h.Host.MemTotal < 0 {
		return errors.New("invalid host resources")
	}
	if h.Host.TZ != "" {
		if _, err := time.LoadLocation(h.Host.TZ); err != nil {
			return errors.New("invalid host timezone")
		}
	}
	if len(h.Capabilities) > 16 {
		return errors.New("too many capabilities")
	}
	seen := make(map[string]bool, len(h.Capabilities))
	for _, capability := range h.Capabilities {
		if seen[capability] || !capabilityPattern.MatchString(capability) {
			return errors.New("invalid or duplicate capability")
		}
		seen[capability] = true
	}
	return nil
}

type Welcome struct {
	ServerID   string          `json:"server_id"`
	Protocol   int             `json:"protocol"`
	ServerTime int64           `json:"server_time"`
	Config     json.RawMessage `json:"config"`
}
type (
	Ack   struct{}
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
)

type Command struct {
	Name     string          `json:"name"`
	Args     json.RawMessage `json:"args"`
	TimeoutS int             `json:"timeout_s"`
}
type (
	CommandAck      struct{}
	CommandProgress json.RawMessage
)

func (p CommandProgress) MarshalJSON() ([]byte, error) { return json.RawMessage(p).MarshalJSON() }
func (p *CommandProgress) UnmarshalJSON(data []byte) error {
	var raw json.RawMessage
	if err := raw.UnmarshalJSON(data); err != nil {
		return err
	}
	*p = CommandProgress(raw)
	return nil
}

type CommandResult struct {
	Name       string          `json:"name"`
	OK         bool            `json:"ok"`
	StartedAt  int64           `json:"started_at"`
	FinishedAt int64           `json:"finished_at"`
	Result     json.RawMessage `json:"result"`
	Error      *ResultError    `json:"error"`
}
type (
	ResultError = Error
	Report      struct {
		Name string          `json:"name"`
		Data json.RawMessage `json:"data"`
	}
)
