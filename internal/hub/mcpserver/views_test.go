package mcpserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/clock"
)

// TestS27_SEC_2_ViewsNameFieldsOfTheAPI: a renamed field would silently vanish from the answers of the tools.
func TestS27_SEC_2_ViewsNameFieldsOfTheAPI(t *testing.T) {
	data, err := os.ReadFile("../../../docs/api-reference.md")
	if err != nil {
		t.Fatal(err)
	}
	for key, fields := range views {
		kind, part, nested := strings.Cut(key, " ")
		_, section, found := strings.Cut(string(data), "\n### "+kind+"\n")
		section, _, _ = strings.Cut(section, "\n###")
		if !found {
			t.Errorf("no type %s in the API reference", kind)
			continue
		}
		indent := ""
		if nested {
			_, section, _ = strings.Cut(section, "\n- `"+part+"`")
			section, _, _ = strings.Cut(section, "\n- `")
			indent = "  "
		}
		for _, name := range fields {
			if !regexp.MustCompile("(?m)^" + indent + "- `" + name + "`").MatchString(section) {
				t.Errorf("%s has no field %s", key, name)
			}
		}
	}
}

func TestS27_SRV_5_APanicOfAToolStaysInIt(t *testing.T) {
	out, err := safely("broken", func(noInput) (any, error) {
		var missing map[string]int
		missing["x"]++
		return "never", nil
	}, noInput{})
	if out != nil || err == nil || !strings.Contains(err.Error(), "internal error") {
		t.Errorf("out %v, error %v", out, err)
	}
}

func TestS27_TLS_1_TimesInsideAServerAreReadable(t *testing.T) {
	item := map[string]any{"name": "db", "down_since_ms": json.Number("1767225600000"), "secret": "new field"}
	got := view("hostmetrics.LatestResult containers", item)
	if got["down_since"] != "2026-01-01T00:00:00Z" || got["secret"] != nil {
		t.Errorf("container: %v", got)
	}
}

func TestS27_TLS_1_OverviewNamesWhatCouldNotBeRead(t *testing.T) {
	hub := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/dashboard/summary") {
			_, _ = fmt.Fprint(w, `{"sites":{"total":2},"servers":null}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"items":[],"running":[]}`)
	})
	c := &caller{hub: hub, request: httptest.NewRequest(http.MethodPost, path, nil), clock: clock.Real()}
	out, err := c.overview(noInput{})
	if text := fmt.Sprint(out); err != nil || !strings.Contains(text, "could_not_be_read:[servers]") || !strings.Contains(text, "sites:map[total:2]") {
		t.Errorf("%v %v", out, err)
	}
}
