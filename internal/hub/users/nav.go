package users

import (
	"encoding/json"
	"fmt"
)

// Nav is how a user arranged the sidebar: section ids in the order chosen and the ones put under "More". Both lists
// empty is the standard menu. The sections belong to the SPA, the hub only keeps the ids (S0-NAV-1).
type Nav struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

// Lists returns the menu with an empty list where one is missing, as the API shows it.
func (n Nav) Lists() Nav {
	if n.Order == nil {
		n.Order = []string{}
	}
	if n.Hidden == nil {
		n.Hidden = []string{}
	}
	return n
}

// Scan reads the stored JSON.
func (n *Nav) Scan(src any) error {
	text, ok := src.(string)
	if !ok {
		return fmt.Errorf("users.nav: unexpected %T", src)
	}
	return json.Unmarshal([]byte(text), n)
}
