package seal

import (
	"strings"
	"testing"
)

func TestSealOpenRoundTrip(t *testing.T) {
	s, err := New("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}

	plain := "totp-secret-value-Ω≈≠"
	sealed, err := s.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !IsSealed(sealed) {
		t.Fatalf("sealed value missing prefix: %q", sealed)
	}
	if sealed == plain || strings.Contains(sealed, plain) {
		t.Fatal("sealed value leaks plaintext")
	}

	got, err := s.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if got != plain {
		t.Fatalf("round trip = %q, want %q", got, plain)
	}
}

func TestSealPassesThroughLegacyPlaintext(t *testing.T) {
	s, err := New("some-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Open("legacy-plaintext")
	if err != nil {
		t.Fatal(err)
	}
	if got != "legacy-plaintext" {
		t.Fatalf("plaintext passthrough = %q", got)
	}
}

func TestSealWrongKeyFails(t *testing.T) {
	a, _ := New("key-one-key-one-key-one-key-one")
	b, _ := New("key-two-key-two-key-two-key-two")

	sealed, err := a.Seal("secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(sealed); err == nil {
		t.Fatal("decrypting with a different key succeeded")
	}
}

func TestSealEmptyAndRandom(t *testing.T) {
	s, _ := New("x")
	empty, err := s.Seal("")
	if err != nil || empty != "" {
		t.Fatalf("Seal(\"\") = %q, %v", empty, err)
	}
	// Two sealings of the same value must differ (random nonce).
	s1, _ := s.Seal("same")
	s2, _ := s.Seal("same")
	if s1 == s2 {
		t.Fatal("sealing is not randomized")
	}
}