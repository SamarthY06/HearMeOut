package crypto

import (
	"crypto/rand"
	"encoding/base64"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"
)

func newTestSealer(t *testing.T) *Sealer {
	t.Helper()
	key := make([]byte, chacha20poly1305.KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("key: %v", err)
	}
	s, err := NewSealer(base64.StdEncoding.EncodeToString(key), "k1")
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	return s
}

func TestSealOpenRoundTrip(t *testing.T) {
	s := newTestSealer(t)
	aad := []byte("session-1")
	plaintext := []byte("i had a really hard day today")
	cipher, nonce, err := s.Seal(plaintext, aad)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if string(cipher) == string(plaintext) {
		t.Fatal("ciphertext equals plaintext")
	}
	got, err := s.Open(cipher, nonce, aad)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if string(got) != string(plaintext) {
		t.Errorf("round trip = %q, want %q", got, plaintext)
	}
}

func TestOpenWrongAADFails(t *testing.T) {
	s := newTestSealer(t)
	cipher, nonce, _ := s.Seal([]byte("secret"), []byte("session-1"))
	if _, err := s.Open(cipher, nonce, []byte("session-2")); err == nil {
		t.Error("Open with wrong AAD should fail (replay protection)")
	}
}

func TestTamperFails(t *testing.T) {
	s := newTestSealer(t)
	cipher, nonce, _ := s.Seal([]byte("secret"), nil)
	cipher[0] ^= 0xff
	if _, err := s.Open(cipher, nonce, nil); err == nil {
		t.Error("Open of tampered ciphertext should fail")
	}
}

func TestNilSealerDisabled(t *testing.T) {
	s, err := NewSealer("", "")
	if err != nil {
		t.Fatalf("NewSealer empty: %v", err)
	}
	if s != nil {
		t.Fatal("empty key should yield a nil sealer (encryption disabled)")
	}
	if s.KeyID() != "" {
		t.Error("nil sealer KeyID should be empty")
	}
}

func TestBadKeyLength(t *testing.T) {
	if _, err := NewSealer(base64.StdEncoding.EncodeToString([]byte("tooshort")), "k1"); err == nil {
		t.Error("short key should error")
	}
}
