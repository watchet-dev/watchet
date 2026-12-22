package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 codes use HMAC-SHA1, which authenticator apps expect.
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP codes (RFC 6238) and recovery codes (Stage 18, S18-OTP-1, S18-OTP-2).
const (
	totpPeriod     = 30
	totpSecretSize = 20
	recoveryCount  = 10
	recoveryLength = 10
	// recoveryAlphabet is Crockford's base32 in lower case: no i, l, o or u, so nothing looks alike.
	recoveryAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret returns a new random secret.
func NewTOTPSecret() []byte {
	secret := make([]byte, totpSecretSize)
	_, _ = rand.Read(secret)
	return secret
}

// EncodeTOTPSecret writes a secret as unpadded base32, the form authenticator apps take.
func EncodeTOTPSecret(secret []byte) string { return base32NoPad.EncodeToString(secret) }

// DecodeTOTPSecret reads a secret written by EncodeTOTPSecret.
func DecodeTOTPSecret(text string) ([]byte, error) { return base32NoPad.DecodeString(text) }

// TOTPURI returns the otpauth URI that a QR code carries.
func TOTPURI(account string, secret []byte) string {
	q := url.Values{}
	q.Set("secret", EncodeTOTPSecret(secret))
	q.Set("issuer", "Watchet")
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + url.PathEscape("Watchet:"+account) + "?" + q.Encode()
}

// TOTPStep returns the 30-second step that contains t.
func TOTPStep(t time.Time) int64 { return t.Unix() / totpPeriod }

// TOTPCode returns the six-digit code of one step.
func TOTPCode(secret []byte, step int64) string {
	if step < 0 { // before 1970: no such step
		step = 0
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1_000_000)
}

// totpDigits returns the code without spaces when it has the form of an authenticator code.
func totpDigits(code string) (string, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return "", false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	return code, true
}

// matchTOTP returns the step, within one step of now and later than last, whose code is the one given.
func matchTOTP(secret []byte, code string, now time.Time, last int64) (int64, bool) {
	code, ok := totpDigits(code)
	if !ok {
		return 0, false
	}
	current := TOTPStep(now)
	var found int64
	matched := false
	for step := current - 1; step <= current+1; step++ {
		same := subtle.ConstantTimeCompare([]byte(TOTPCode(secret, step)), []byte(code)) == 1
		if same && step > last && !matched {
			found, matched = step, true
		}
	}
	return found, matched
}

// newRecoveryCodes returns ten codes to show once and their hashes to store.
func newRecoveryCodes(key []byte, userID string) ([]string, [][32]byte) {
	codes := make([]string, recoveryCount)
	hashes := make([][32]byte, recoveryCount)
	raw := make([]byte, recoveryLength)
	for i := range codes {
		_, _ = rand.Read(raw)
		var code strings.Builder
		for j, b := range raw {
			if j == recoveryLength/2 {
				code.WriteByte('-')
			}
			code.WriteByte(recoveryAlphabet[b&31])
		}
		codes[i] = code.String()
		hashes[i], _ = recoveryHash(key, userID, codes[i])
	}
	return codes, hashes
}

// recoveryHash normalizes a recovery code as typed (any case, spaces and dashes, o for 0, i and l for 1) and
// returns its stored hash; false when it cannot be a recovery code.
func recoveryHash(key []byte, userID, code string) ([32]byte, bool) {
	var normal strings.Builder
	for _, c := range strings.ToLower(code) {
		switch c {
		case ' ', '-':
			continue
		case 'o':
			c = '0'
		case 'i', 'l':
			c = '1'
		}
		if !strings.ContainsRune(recoveryAlphabet, c) {
			return [32]byte{}, false
		}
		normal.WriteRune(c)
	}
	if normal.Len() != recoveryLength {
		return [32]byte{}, false
	}
	plain := sha256.Sum256([]byte("watchet-recovery\x00" + userID + "\x00" + normal.String()))
	return keyedHash(key, plain[:]), true
}

// keyedHash adds the hub's recovery key to the plain hash of a code. A code is short enough to be found by trying them
// all against a plain hash, so a copy of the database without the hub key must not hold one (S18-OTP-4).
func keyedHash(key, plain []byte) [32]byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(plain)
	return [32]byte(mac.Sum(nil))
}
