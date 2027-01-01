package mcpserver

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestS27_SEC_2_ViewsNameFieldsOfTheAPI: a renamed field would silently vanish from the answers of the tools.
func TestS27_SEC_2_ViewsNameFieldsOfTheAPI(t *testing.T) {
	data, err := os.ReadFile("../../../docs/api-reference.md")
	if err != nil {
		t.Fatal(err)
	}
	for kind, fields := range views {
		_, section, found := strings.Cut(string(data), "\n### "+kind+"\n")
		section, _, _ = strings.Cut(section, "\n###")
		if !found {
			t.Errorf("no type %s in the API reference", kind)
			continue
		}
		for _, name := range fields {
			if !regexp.MustCompile("(?m)^- `" + name + "`").MatchString(section) {
				t.Errorf("%s has no field %s", kind, name)
			}
		}
	}
}
