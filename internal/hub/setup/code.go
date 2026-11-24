// Package setup serves the first-run onboarding flow.
package setup

import (
	"crypto/rand"
	"encoding/binary"
	"strings"
	"unicode"
)

const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func newCode() string {
	var entropy [8]byte
	rand.Read(entropy[:])
	n := binary.BigEndian.Uint64(entropy[:])
	var compact [12]byte
	for i := range compact {
		compact[i] = alphabet[n&31]
		n >>= 5
	}
	return string(compact[:4]) + "-" + string(compact[4:8]) + "-" + string(compact[8:])
}

// NormalizeCode removes separators and accepts Crockford's common aliases.
func NormalizeCode(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		switch r = unicode.ToUpper(r); r {
		case 'O':
			return '0'
		case 'I', 'L':
			return '1'
		default:
			return r
		}
	}, value)
}
