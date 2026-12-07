package agentdist

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestS5_INS_5_ResticPin(t *testing.T) {
	t.Parallel()
	if ResticVersion == "" {
		t.Fatal("missing release version")
	}
	for _, arch := range []string{"amd64", "arm64", "arm"} {
		digest, err := hex.DecodeString(ResticSHA256[arch])
		if err != nil || len(digest) != sha256.Size {
			t.Errorf("missing or invalid SHA-256 for %s", arch)
		}
	}
}
