package setup

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

const scramIterations = 4096 // PostgreSQL's own number

// grantSQL returns sql with written, the password as the plan has it, replaced by what the server gets. PostgreSQL gets
// a SCRAM verifier: a server that logs statements would otherwise keep the password itself in its log (S5-SET-15).
func (s databaseServer) grantSQL(sql, written, password string) (string, error) {
	if password == "" || written == "" {
		return sql, nil
	}
	if s.Kind == "postgres" {
		salt := make([]byte, 16)
		_, _ = rand.Read(salt)
		verifier, err := scramVerifier(password, salt)
		if err != nil {
			return "", err
		}
		return strings.ReplaceAll(sql, sqlString(written), sqlString(verifier)), nil
	}
	return strings.ReplaceAll(sql, written, password), nil
}

// scramVerifier is what PostgreSQL stores for a password with scram-sha-256 (RFC 5803), and what it also accepts in
// place of one. A password outside printable ASCII is returned as it is: PostgreSQL normalizes it first.
func scramVerifier(password string, salt []byte) (string, error) {
	if strings.ContainsFunc(password, func(c rune) bool { return c < ' ' || c > '~' }) {
		return password, nil
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, scramIterations, sha256.Size)
	if err != nil {
		return "", err
	}
	stored := sha256.Sum256(scramKey(salted, "Client Key"))
	encode := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", scramIterations, encode(salt), encode(stored[:]),
		encode(scramKey(salted, "Server Key"))), nil
}

func scramKey(salted []byte, name string) []byte {
	mac := hmac.New(sha256.New, salted)
	mac.Write([]byte(name))
	return mac.Sum(nil)
}
