package setup

import (
	"regexp"
	"testing"
)

func TestS0_SETUP_2_CodeNormalization(t *testing.T) {
	t.Parallel()
	pattern := regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`)
	for range 100 {
		if code := newCode(); !pattern.MatchString(code) {
			t.Fatal("invalid generated code")
		}
	}
	if got := NormalizeCode("oI- l a"); got != "011A" {
		t.Fatalf("normalization: %q", got)
	}
}

func FuzzSetupCode(f *testing.F) {
	f.Add(" oL I-2345 ")
	f.Add("")
	f.Add("λ0\u2003X")
	f.Fuzz(func(t *testing.T, input string) {
		once := NormalizeCode(input)
		if twice := NormalizeCode(once); twice != once {
			t.Fatal("normalization is not idempotent")
		}
	})
}
