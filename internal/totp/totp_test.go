package totp

import (
	"strings"
	"testing"
	"time"
)

func TestGenerateAndVerifyRFC6238(t *testing.T) {
	// Known RFC 6238 test vector secret ("12345678901234567890" in ASCII -> Base32).
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	at := time.Unix(59, 0).UTC()

	code, err := Code(secret, at)
	if err != nil {
		t.Fatalf("Code failed: %v", err)
	}
	if code != "287082" {
		t.Fatalf("RFC 6238 T=59 code = %q, want 287082", code)
	}

	if !Verify(secret, code, at) {
		t.Fatal("Verify failed for exact step")
	}
	if !Verify(secret, code, at.Add(25*time.Second)) {
		t.Fatal("Verify failed within +/-1 step window")
	}
	if Verify(secret, "000000", at) {
		t.Fatal("Verify accepted invalid code")
	}
}

func TestGenerateSecretAndQR(t *testing.T) {
	s1, err := GenerateSecret()
	if err != nil || len(s1) < 16 {
		t.Fatalf("GenerateSecret failed: %q, %v", s1, err)
	}
	s2, _ := GenerateSecret()
	if s1 == s2 {
		t.Fatal("GenerateSecret returned duplicate secret")
	}

	uri := OTPAuthURL("My Blog", "admin", s1)
	if !strings.HasPrefix(uri, "otpauth://totp/") || !strings.Contains(uri, s1) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}

	qr, err := QRDataURI(uri)
	if err != nil || !strings.HasPrefix(qr, "data:image/png;base64,") {
		t.Fatalf("QRDataURI failed: %v", err)
	}
}
