package ticket

import (
	"encoding/base64"
	"testing"
)

// NFR-04: token QR minimal 128 bit dan tidak berulang.
func TestQRTokenEntropy(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		tok := generateQrToken()
		raw, err := base64.RawURLEncoding.DecodeString(tok)
		if err != nil || len(raw)*8 < 128 {
			t.Fatalf("token %q: %d bit", tok, len(raw)*8)
		}
		if seen[tok] {
			t.Fatal("token berulang")
		}
		seen[tok] = true
	}
}
