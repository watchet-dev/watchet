package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"strings"
)

const (
	maxPlaintext = 64 << 10
	nonceSize    = 12
	tagSize      = 16
)

var (
	rawURL          = base64.RawURLEncoding.Strict()
	validIdentifier = regexp.MustCompile(`^[a-z_][a-z_0-9]*$`)
	errEnvelope     = errors.New("invalid secrets envelope")
	errField        = errors.New("unregistered encrypted field")
)

// RegisterField declares an encrypted column before the registry is frozen.
func (k *Keyring) RegisterField(table, column string) error {
	f := field{table, column}
	switch {
	case k.frozen:
		return errors.New("encrypted field registry is frozen")
	case !validIdentifier.MatchString(table) || !validIdentifier.MatchString(column):
		return errors.New("invalid encrypted field identifiers")
	case slices.Contains(k.fields, f):
		return errors.New("duplicate encrypted field")
	}
	k.fields = append(k.fields, f)
	return nil
}

// Freeze completes encrypted field registration.
func (k *Keyring) Freeze() { k.frozen = true }

// Seal encrypts plaintext for the supplied registered field and row.
func (k *Keyring) Seal(table, column, row string, plain []byte) (string, error) {
	if !slices.Contains(k.fields, field{table, column}) {
		return "", errField
	}
	if len(plain) > maxPlaintext {
		return "", errors.New("secret exceeds 64 KiB")
	}
	nonce := make([]byte, nonceSize, nonceSize+len(plain)+tagSize)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := k.keys[k.active].Seal(nonce, nonce, plain, associatedData(table, column, row))
	return "v1:" + k.active + ":" + rawURL.EncodeToString(sealed), nil
}

// Open authenticates and decrypts an envelope for the supplied field and row.
func (k *Keyring) Open(table, column, row, envelope string) ([]byte, error) {
	if !slices.Contains(k.fields, field{table, column}) {
		return nil, errField
	}
	id, payload := splitEnvelope(envelope)
	key := k.keys[id]
	if key == nil || len(payload) > rawURL.EncodedLen(maxPlaintext+nonceSize+tagSize) ||
		strings.ContainsAny(payload, "\r\n") {
		return nil, errEnvelope
	}
	data, err := rawURL.DecodeString(payload)
	if err != nil || len(data) < nonceSize+tagSize {
		return nil, errEnvelope
	}
	plain, err := key.Open(nil, data[:nonceSize], data[nonceSize:], associatedData(table, column, row))
	if err != nil {
		return nil, errEnvelope
	}
	return plain, nil
}

func splitEnvelope(envelope string) (id, payload string) {
	version, rest, _ := strings.Cut(envelope, ":")
	id, payload, ok := strings.Cut(rest, ":")
	if version != "v1" || !ok || len(id) != 16 || strings.ToLower(id) != id {
		return "", ""
	}
	if _, err := hex.DecodeString(id); err != nil {
		return "", ""
	}
	return id, payload
}

func displayKID(envelope string) string {
	if id, _ := splitEnvelope(envelope); id != "" {
		return id
	}
	return "unknown"
}

func associatedData(table, column, row string) []byte {
	return []byte("watchet/v1\x00" + table + "\x00" + column + "\x00" + row)
}

// MaskPrefix starts every masked value, so a client that sends one back can be told apart.
const MaskPrefix = "••••"

// Mask obscures a secret for API responses.
func Mask(s string) string {
	chars := []rune(s)
	if len(chars) < 12 {
		return MaskPrefix
	}
	return MaskPrefix + string(chars[len(chars)-4:])
}
