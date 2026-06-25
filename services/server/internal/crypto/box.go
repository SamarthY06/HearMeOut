// Package crypto provides application-layer encryption for conversation content
// (chat messages and call transcripts) so that Postgres only ever stores
// ciphertext. A leaked DB dump or SQL-injection therefore yields nothing
// readable; plaintext only exists transiently in the API process, which holds
// the data key. Admins read conversations through the API (which decrypts and
// audits the access), never by querying the database directly.
//
// The cipher is XChaCha20-Poly1305 (AEAD, 24-byte random nonce, 16-byte tag).
// The 32-byte key is supplied out-of-band (env/KMS), never stored in the DB or
// the repo.
package crypto

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"golang.org/x/crypto/chacha20poly1305"
)

// ErrNoKey is returned when a Sealer is asked to operate without a key.
var ErrNoKey = errors.New("crypto: no encryption key configured")

// Sealer encrypts and decrypts conversation content with a single symmetric
// data key. A nil *Sealer is valid and means "encryption disabled" (dev only):
// callers fall back to storing plaintext.
type Sealer struct {
	key   []byte
	keyID string
}

// NewSealer builds a Sealer from a base64-encoded 32-byte key. An empty key
// returns (nil, nil): encryption is disabled and the caller stores plaintext.
// keyID labels which key version sealed a row, enabling future rotation.
func NewSealer(b64Key, keyID string) (*Sealer, error) {
	if b64Key == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(b64Key)
	if err != nil {
		return nil, fmt.Errorf("crypto: decode key: %w", err)
	}
	if len(key) != chacha20poly1305.KeySize {
		return nil, fmt.Errorf("crypto: key must be %d bytes (got %d)", chacha20poly1305.KeySize, len(key))
	}
	if keyID == "" {
		keyID = "k1"
	}
	return &Sealer{key: key, keyID: keyID}, nil
}

// KeyID identifies the key version (stored alongside ciphertext for rotation).
func (s *Sealer) KeyID() string {
	if s == nil {
		return ""
	}
	return s.keyID
}

// Seal encrypts plaintext, returning ciphertext and the random nonce used. The
// session id is bound as additional authenticated data so a ciphertext cannot
// be replayed into a different session.
func (s *Sealer) Seal(plaintext []byte, aad []byte) (ciphertext, nonce []byte, err error) {
	if s == nil {
		return nil, nil, ErrNoKey
	}
	aead, err := chacha20poly1305.NewX(s.key)
	if err != nil {
		return nil, nil, fmt.Errorf("crypto: aead: %w", err)
	}
	nonce = make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("crypto: nonce: %w", err)
	}
	return aead.Seal(nil, nonce, plaintext, aad), nonce, nil
}

// Open decrypts ciphertext produced by Seal with the same aad.
func (s *Sealer) Open(ciphertext, nonce, aad []byte) ([]byte, error) {
	if s == nil {
		return nil, ErrNoKey
	}
	aead, err := chacha20poly1305.NewX(s.key)
	if err != nil {
		return nil, fmt.Errorf("crypto: aead: %w", err)
	}
	pt, err := aead.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("crypto: open: %w", err)
	}
	return pt, nil
}
