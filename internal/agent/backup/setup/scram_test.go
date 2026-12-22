package setup

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestS5_SET_15_PostgresGetsAVerifierNotThePassword(t *testing.T) {
	// The example exchange of RFC 7677: the server proves itself with the key of the verifier.
	salt, _ := base64.StdEncoding.DecodeString("W22ZaJ0SNY7soEsUEjb6gQ==")
	const exchange = "n=user,r=rOprNGfwEbeRWgbNEkqO,r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0," +
		"s=W22ZaJ0SNY7soEsUEjb6gQ==,i=4096,c=biws,r=rOprNGfwEbeRWgbNEkqO%hvYDpWUa2RaTCAfuxFIlj)hNlF$k0"
	verifier, err := scramVerifier("pencil", salt)
	if err != nil || !strings.HasPrefix(verifier, "SCRAM-SHA-256$4096:W22ZaJ0SNY7soEsUEjb6gQ==$") {
		t.Fatalf("verifier %q (%v)", verifier, err)
	}
	key, _ := base64.StdEncoding.DecodeString(verifier[strings.LastIndexByte(verifier, ':')+1:])
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(exchange))
	if got := base64.StdEncoding.EncodeToString(mac.Sum(nil)); got != "6rriTRBi23WpRR/wtup+mMhUZUn/dB5nLTJRsjl95G4=" {
		t.Fatalf("server signature %s", got)
	}

	const password = "Canary0Password0Canary0Password0"
	for _, written := range []string{password, "<password>"} { // the plan setup runs, and the one it prints
		for _, exists := range []bool{false, true} {
			plan := postgresGrant([]string{"app"}, false, exists, true, written)
			sql, err := databaseServer{Kind: "postgres"}.grantSQL(plan, written, password)
			if err != nil || strings.Contains(sql, password) || strings.Contains(sql, "<password>") ||
				!strings.Contains(sql, " PASSWORD 'SCRAM-SHA-256$4096:") {
				t.Fatalf("PostgreSQL SQL: %s (%v)", sql, err)
			}
		}
	}
	sql, err := databaseServer{Kind: "mysql"}.grantSQL(mysqlGrant(false, false, true, "<password>"), "<password>", password)
	if err != nil || !strings.Contains(sql, "'"+password+"'") {
		t.Fatalf("MySQL SQL: %s (%v)", sql, err)
	}
}
