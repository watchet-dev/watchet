package access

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

// Permission returns the key a Permitted policy requires, or an empty string.
func (p Policy) Permission() string { return p.permission }

// Name returns the registered policy name.
func (p Policy) Name() string { return p.name }

// MachineKind returns the machine authenticator kind, or an empty string for browser routes.
func (p Policy) MachineKind() string { return p.machineKind }
