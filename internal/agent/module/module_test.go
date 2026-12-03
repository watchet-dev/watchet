package module

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestS1_AGT_7_S1_AGT_8_Modules(t *testing.T) {
	var current string
	var r Registry
	if err := r.Register(Module{Name: "demo", ApplyConfig: func(raw json.RawMessage) error {
		if string(raw) == "null" {
			return errors.New("invalid")
		}
		return json.Unmarshal(raw, &current)
	}}); err != nil {
		t.Fatal(err)
	}
	r.Freeze()
	if err := r.Register(Module{Name: "late"}); err == nil {
		t.Fatal("late registration")
	}
	if names := r.Names(); len(names) != 1 || names[0] != "demo" {
		t.Fatal(names)
	}
	r.Apply([]byte("{\"unknown\":2,\"demo\":\"first\"}"))
	r.Apply([]byte("{\"demo\":null}"))
	if current != "first" {
		t.Fatal(current)
	}
}
