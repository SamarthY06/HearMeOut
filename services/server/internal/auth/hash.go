package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
)

// e164 is a permissive E.164 check (+ and 8-15 digits).
var e164 = regexp.MustCompile(`^\+[1-9]\d{7,14}$`)

// ValidPhone reports whether phone looks like a valid E.164 number.
func ValidPhone(phone string) bool { return e164.MatchString(phone) }

// HashPhone returns a deterministic, keyed HMAC-SHA256 of the phone number.
// We never store raw phone numbers; this hash is the only linkage and is
// useless without the server-side secret.
func HashPhone(secret, phone string) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(phone))
	return m.Sum(nil)
}

// HashPhoneHex is a convenience returning the hex-encoded phone hash.
func HashPhoneHex(secret, phone string) string {
	return hex.EncodeToString(HashPhone(secret, phone))
}
