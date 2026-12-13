// Package seal encrypts sensitive settings (TOTP secrets, OAuth refresh
// tokens) at rest with AES-GCM, so a database leak or a shared mysqldump
// cannot hand an attacker a working second factor.
//
// Sealed values are self-identifying ("enc:v1:" prefix); values without
// the prefix are treated as legacy plaintext and pass through unchanged,
// so existing installations keep working until the value is rewritten.
package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

// Prefix marks a value as sealed. Bump the version if the scheme changes.
const Prefix = "enc:v1:"

// Sealer encrypts and decrypts setting values with a 32-byte key.
type Sealer struct {
	key []byte
}

// New builds a Sealer from SECRET_KEY. Exactly-32-byte hex or base64
// input is used directly; anything else (e.g. a passphrase) is hashed
// with SHA-256 to derive the key.
func New(secret string) (*Sealer, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("secret must not be empty")
	}
	var key []byte
	if dec, err := hex.DecodeString(strings.TrimSpace(secret)); err == nil && len(dec) == 32 {
		key = dec
	}
	if key == nil {
		if dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(secret)); err == nil && len(dec) == 32 {
			key = dec
		}
	}
	if key == nil {
		sum := sha256.Sum256([]byte(strings.TrimSpace(secret)))
		key = sum[:]
	}
	return &Sealer{key: key}, nil
}

// IsSealed reports whether a stored value carries the sealed prefix.
func IsSealed(value string) bool {
	return strings.HasPrefix(value, Prefix)
}

func (s *Sealer) gcm() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal encrypts a plaintext value. Empty values pass through unchanged.
func (s *Sealer) Seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	gcm, err := s.gcm()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return Prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a sealed value. Values without the prefix are legacy
// plaintext and are returned as-is.
func (s *Sealer) Open(value string) (string, error) {
	if !IsSealed(value) {
		return value, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, Prefix))
	if err != nil {
		return "", errors.New("sealed value is not valid base64")
	}
	gcm, err := s.gcm()
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("sealed value is too short")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", errors.New("sealed value could not be decrypted (wrong SECRET_KEY?)")
	}
	return string(plain), nil
}