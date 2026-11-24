package access

// Policy identifies the access check required by a route.
type Policy struct {
	name string
}

// Public permits requests without credentials.
var Public = Policy{name: "Public"}

// Name returns the registered policy name.
func (p Policy) Name() string { return p.name }
