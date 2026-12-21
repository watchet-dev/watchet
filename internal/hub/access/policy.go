package access

import (
	"slices"
	"strings"
)

// Policy identifies the access check required by a route.
type Policy struct {
	name        string
	machineKind string
	permission  string
}

var (
	Public           = Policy{name: "Public"}
	Session          = Policy{name: "Session"}
	Admin            = Policy{name: "Admin"}
	Member           = Policy{name: "Member"}
	Developer        = Policy{name: "Developer"}
	MemberOrAdmin    = Policy{name: "MemberOrAdmin"}
	DeveloperOrAdmin = Policy{name: "DeveloperOrAdmin"}
	// Owner requires the workspace owner role (S6-OWN-3).
	Owner = Policy{name: "Owner"}
)

// Machine requires the named machine authenticator.
func Machine(kind string) Policy {
	if kind == "" {
		panic("machine policy requires an authenticator kind")
	}
	return Policy{name: "Machine(" + kind + ")", machineKind: kind}
}

// Permitted requires workspace membership that holds the permission key (S6-PERM-2): the owner, or a developer
// granted the key. A hub admin who is not a member is refused like anyone else (D-5).
func Permitted(key string) Policy {
	if key == "" {
		panic("permission policy requires a key")
	}
	return Policy{name: "Permitted(" + key + ")", permission: key}
}

// PermittedAny requires workspace membership that holds at least one of the keys, as Permitted does for one
// (S17-GRP-2).
func PermittedAny(keys ...string) Policy {
	if len(keys) == 0 || slices.ContainsFunc(keys, func(key string) bool { return key == "" || strings.Contains(key, "|") }) {
		panic("permission policy requires keys")
	}
	joined := strings.Join(keys, "|")
	return Policy{name: "PermittedAny(" + joined + ")", permission: joined}
}

// keys returns the permission keys of a Permitted or PermittedAny policy.
func (p Policy) keys() []string { return strings.Split(p.permission, "|") }

// Name returns the registered policy name.
func (p Policy) Name() string { return p.name }

// MachineKind returns the machine authenticator kind, or an empty string for browser routes.
func (p Policy) MachineKind() string { return p.machineKind }
