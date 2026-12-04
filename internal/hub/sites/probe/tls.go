package probe

import "time"

// TLSResult describes the leaf certificate and connection outcome.
type TLSResult struct {
	CheckedMS               int64
	Connected               bool
	Error                   string
	Issuer, Subject, Serial string
	SANs                    []string
	NotBefore, NotAfter     time.Time
	ChainValid, HostnameOK  bool
}
