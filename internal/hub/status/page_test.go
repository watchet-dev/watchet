package status

import (
	"slices"
	"testing"
)

func TestS21_PG_1_NoTwoPagesShareACode(t *testing.T) {
	t.Parallel()
	made := []string{"first", "second", "third"}
	var asked []string
	code, err := freeCode(
		func() string { next := made[0]; made = made[1:]; return next },
		func(code string) (bool, error) { asked = append(asked, code); return code != "third", nil },
	)
	if err != nil || code != "third" || !slices.Equal(asked, []string{"first", "second", "third"}) {
		t.Errorf("code %q after %v, %v, want the first one no page has", code, asked, err)
	}
}
