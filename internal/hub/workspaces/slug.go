package workspaces

import (
	"crypto/rand"
	"encoding/base32"
	"strings"
)

// DeriveSlug makes the default slug for a new workspace.
func DeriveSlug(name string) string {
	var slug strings.Builder
	gap := false
	for _, ch := range name {
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') {
			gap = slug.Len() != 0
			continue
		}
		if slug.Len() == 40 || gap && slug.Len() == 39 {
			break
		}
		if gap {
			slug.WriteByte('-')
		}
		slug.WriteRune(ch)
		gap = false
	}
	if slug.Len() < 2 {
		var suffix [4]byte
		rand.Read(suffix[:])
		return "ws-" + strings.ToLower(base32.StdEncoding.EncodeToString(suffix[:])[:6])
	}
	return slug.String()
}
