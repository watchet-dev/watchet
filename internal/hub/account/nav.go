package account

import (
	"fmt"
	"regexp"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/users"
)

const maxNavIDs = 50

var navID = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// navError validates both lists of a sidebar menu (S0-NAV-2).
func navError(nav users.Nav) *httpx.FieldError {
	for _, ids := range [][]string{nav.Order, nav.Hidden} {
		if len(ids) > maxNavIDs {
			return &httpx.FieldError{Code: "too_long", Message: fmt.Sprintf("a list has at most %d sections", maxNavIDs)}
		}
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if !navID.MatchString(id) || seen[id] {
				return &httpx.FieldError{Code: "invalid", Message: "expected section ids, each once"}
			}
			seen[id] = true
		}
	}
	return nil
}
