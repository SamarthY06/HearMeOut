package social

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testKID = "test-key-1"
	testAud = "aud-123.apps.googleusercontent.com"
	testIss = "https://accounts.google.com"
)

var fixedNow = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }

func encodeUint(i int) string {
	var b []byte
	for i > 0 {
		b = append([]byte{byte(i & 0xff)}, b...)
		i >>= 8
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// jwksServer serves a JWKS containing pub under kid.
func jwksServer(t *testing.T, kid string, pub *rsa.PublicKey) *httptest.Server {
	t.Helper()
	body := map[string]any{
		"keys": []map[string]string{{
			"kty": "RSA",
			"kid": kid,
			"alg": "RS256",
			"use": "sig",
			"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e":   encodeUint(pub.E),
		}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func mint(t *testing.T, key *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return s
}

func baseClaims() jwt.MapClaims {
	now := fixedNow()
	return jwt.MapClaims{
		"iss":            testIss,
		"aud":            testAud,
		"sub":            "subject-abc",
		"email":          "user@example.com",
		"email_verified": true,
		"iat":            now.Add(-time.Minute).Unix(),
		"exp":            now.Add(time.Hour).Unix(),
	}
}

func newTestVerifier(t *testing.T, key *rsa.PrivateKey) Verifier {
	srv := jwksServer(t, testKID, &key.PublicKey)
	return newOIDCVerifier("google", map[string]bool{testIss: true}, testAud, srv.URL,
		WithHTTPClient(srv.Client()), WithClock(fixedNow))
}

func TestVerify_ValidToken(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	v := newTestVerifier(t, key)

	id, err := v.Verify(context.Background(), mint(t, key, testKID, baseClaims()))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if id.Provider != "google" || id.Subject != "subject-abc" || id.Email != "user@example.com" || !id.EmailVerified {
		t.Errorf("unexpected identity: %+v", id)
	}
}

func TestVerify_EmailVerifiedAsString(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	v := newTestVerifier(t, key)
	claims := baseClaims()
	claims["email_verified"] = "true" // Apple sends a string
	id, err := v.Verify(context.Background(), mint(t, key, testKID, claims))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !id.EmailVerified {
		t.Error("email_verified string \"true\" not parsed as true")
	}
}

func TestVerify_Rejections(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	otherKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	v := newTestVerifier(t, key)
	ctx := context.Background()

	t.Run("wrong audience", func(t *testing.T) {
		claims := baseClaims()
		claims["aud"] = "someone-else"
		if _, err := v.Verify(ctx, mint(t, key, testKID, claims)); err == nil {
			t.Error("expected wrong-audience rejection")
		}
	})

	t.Run("wrong issuer", func(t *testing.T) {
		claims := baseClaims()
		claims["iss"] = "https://evil.example.com"
		if _, err := v.Verify(ctx, mint(t, key, testKID, claims)); err == nil {
			t.Error("expected wrong-issuer rejection")
		}
	})

	t.Run("expired", func(t *testing.T) {
		claims := baseClaims()
		claims["exp"] = fixedNow().Add(-time.Hour).Unix()
		if _, err := v.Verify(ctx, mint(t, key, testKID, claims)); err == nil {
			t.Error("expected expired rejection")
		}
	})

	t.Run("bad signature (unknown signing key)", func(t *testing.T) {
		// Signed by otherKey but the JWKS only has key; signature won't verify.
		if _, err := v.Verify(ctx, mint(t, otherKey, testKID, baseClaims())); err == nil {
			t.Error("expected bad-signature rejection")
		}
	})

	t.Run("missing subject", func(t *testing.T) {
		claims := baseClaims()
		delete(claims, "sub")
		if _, err := v.Verify(ctx, mint(t, key, testKID, claims)); err == nil {
			t.Error("expected missing-subject rejection")
		}
	})

	t.Run("HS256 downgrade rejected", func(t *testing.T) {
		// A token signed with HMAC must be rejected (alg confusion guard).
		tok := jwt.NewWithClaims(jwt.SigningMethodHS256, baseClaims())
		tok.Header["kid"] = testKID
		s, _ := tok.SignedString([]byte("secret"))
		if _, err := v.Verify(ctx, s); err == nil {
			t.Error("expected HS256 rejection")
		}
	})
}
