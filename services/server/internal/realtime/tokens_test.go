package realtime

import (
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func TestConnectionToken_Claims(t *testing.T) {
	m := NewTokenMinter("centrifugo-secret")
	tok, ttl, err := m.ConnectionToken("user-123")
	if err != nil {
		t.Fatalf("ConnectionToken: %v", err)
	}
	if ttl <= 0 {
		t.Errorf("ttl = %v, want > 0", ttl)
	}
	claims := parse(t, tok, "centrifugo-secret")
	if claims["sub"] != "user-123" {
		t.Errorf("sub = %v, want user-123", claims["sub"])
	}
	if _, ok := claims["channel"]; ok {
		t.Error("connection token should not carry a channel claim")
	}
}

func TestSubscriptionToken_Claims(t *testing.T) {
	m := NewTokenMinter("centrifugo-secret")
	tok, err := m.SubscriptionToken("user-123", "session:abc")
	if err != nil {
		t.Fatalf("SubscriptionToken: %v", err)
	}
	claims := parse(t, tok, "centrifugo-secret")
	if claims["sub"] != "user-123" {
		t.Errorf("sub = %v, want user-123", claims["sub"])
	}
	if claims["channel"] != "session:abc" {
		t.Errorf("channel = %v, want session:abc", claims["channel"])
	}
}

func TestToken_WrongSecretRejected(t *testing.T) {
	m := NewTokenMinter("right")
	tok, _, _ := m.ConnectionToken("u")
	_, err := jwt.Parse(tok, func(*jwt.Token) (any, error) { return []byte("wrong"), nil })
	if err == nil {
		t.Error("expected verification failure with wrong secret")
	}
}

func parse(t *testing.T, tok, secret string) jwt.MapClaims {
	t.Helper()
	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(tok, claims, func(tk *jwt.Token) (any, error) {
		if _, ok := tk.Method.(*jwt.SigningMethodHMAC); !ok {
			t.Fatal("unexpected signing method")
		}
		return []byte(secret), nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("parse token: %v", err)
	}
	return claims
}
