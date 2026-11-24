package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// NewToken returns a cryptographically random token and its storage hash.
func NewToken(prefix string) (string, [32]byte) {
	var raw [32]byte
	rand.Read(raw[:])
	token := prefix + base64.RawURLEncoding.EncodeToString(raw[:])
	return token, TokenHash(token)
}

// TokenHash returns the lookup key for a bearer token.
func TokenHash(token string) [32]byte { return sha256.Sum256([]byte(token)) }
