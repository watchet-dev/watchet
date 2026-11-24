package access

// Policy identifies the access check required by a route.
type Policy struct {
	name        string
	machineKind string
}

var (
	Public           = Policy{name: "Public"}
	Session          = Policy{name: "Session"}
	Admin            = Policy{name: "Admin"}
	Member           = Policy{name: "Member"}
	Developer        = Policy{name: "Developer"}
	MemberOrAdmin    = Policy{name: "MemberOrAdmin"}
	DeveloperOrAdmin = Policy{name: "DeveloperOrAdmin"}
)

// Machine requires the named machine authenticator.
func Machine(kind string) Policy {
	if kind == "" {
		panic("machine policy requires an authenticator kind")
	}
	return Policy{name: "Machine(" + kind + ")", machineKind: kind}
}

// Name returns the registered policy name.
func (p Policy) Name() string { return p.name }

// MachineKind returns the machine authenticator kind, or an empty string for browser routes.
func (p Policy) MachineKind() string { return p.machineKind }
