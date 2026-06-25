package admin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP (RFC 6238) for admin two-factor auth, implemented without a third-party
// dependency: HMAC-SHA1, 30-second step, 6 digits, compatible with Google
// Authenticator / Authy / 1Password.

const (
	totpDigits = 6
	totpPeriod = 30 * time.Second
	totpIssuer = "HearMeOut Admin"
)

// newTOTPSecret generates a random base32 secret (no padding).
func newTOTPSecret() (string, error) {
	buf := make([]byte, 20) // 160-bit secret per RFC recommendation
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("admin: totp secret: %w", err)
	}
	return strings.TrimRight(base32.StdEncoding.EncodeToString(buf), "="), nil
}

// otpauthURI builds the provisioning URI a QR code encodes.
func otpauthURI(secret, account string) string {
	label := url.PathEscape(totpIssuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", totpIssuer)
	q.Set("digits", fmt.Sprint(totpDigits))
	q.Set("period", fmt.Sprint(int(totpPeriod.Seconds())))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// totpCode computes the code for a secret at time t.
func totpCode(secret string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.DecodeString(padBase32(strings.ToUpper(secret)))
	if err != nil {
		return "", fmt.Errorf("admin: totp decode: %w", err)
	}
	counter := uint64(t.Unix()) / uint64(totpPeriod.Seconds())
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[offset]&0x7f) << 24) | (uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) | uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < totpDigits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", totpDigits, bin%mod), nil
}

// verifyTOTP checks a user-supplied code, allowing +/-1 step for clock skew.
// Constant-time comparison resists timing attacks.
func verifyTOTP(secret, code string) bool {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return false
	}
	now := time.Now()
	for _, skew := range []time.Duration{-totpPeriod, 0, totpPeriod} {
		want, err := totpCode(secret, now.Add(skew))
		if err != nil {
			return false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

func padBase32(s string) string {
	if m := len(s) % 8; m != 0 {
		s += strings.Repeat("=", 8-m)
	}
	return s
}
