package servers

import "encoding/json"

// CommandFilter narrows a command list; an empty field matches every command.
type CommandFilter struct {
	State, Name string
}

// Command is the stored record of a command for a server.
type Command struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Args           json.RawMessage `json:"args"`
	State          string          `json:"state"`
	TimeoutS       int             `json:"timeout_s"`
	Redeliver      bool            `json:"redeliver"`
	UntilMS        *int64          `json:"until_ms"`
	Result         json.RawMessage `json:"result"`
	Error          string          `json:"error"`
	Created        int64           `json:"created"`
	SentMS         *int64          `json:"sent_ms"`
	AckedMS        *int64          `json:"acked_ms"`
	LastProgressMS *int64          `json:"last_progress_ms"`
	FinishedMS     *int64          `json:"finished_ms"`
}
