package calls

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestRoomToken_Claims(t *testing.T) {
	secret := "devsecret0000000000000000000000000000"
	m := NewLiveKitMinter("devkey", secret)
	tok, err := m.RoomToken("user-uuid", "Calm River 1", "session-uuid", time.Hour)
	if err != nil {
		t.Fatalf("RoomToken: %v", err)
	}

	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(tok, claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("parse: %v", err)
	}
	if claims["iss"] != "devkey" {
		t.Errorf("iss = %v, want devkey", claims["iss"])
	}
	if claims["sub"] != "user-uuid" {
		t.Errorf("sub = %v, want user-uuid", claims["sub"])
	}
	if claims["name"] != "Calm River 1" {
		t.Errorf("name = %v, want Calm River 1", claims["name"])
	}
	video, ok := claims["video"].(map[string]any)
	if !ok {
		t.Fatalf("video grant missing or wrong type: %v", claims["video"])
	}
	if video["room"] != "session-uuid" {
		t.Errorf("video.room = %v, want session-uuid", video["room"])
	}
	if video["roomJoin"] != true {
		t.Errorf("video.roomJoin = %v, want true", video["roomJoin"])
	}
	if video["canPublish"] != true || video["canSubscribe"] != true {
		t.Errorf("expected publish+subscribe grants: %v", video)
	}
}

func TestRoomToken_WrongSecretRejected(t *testing.T) {
	m := NewLiveKitMinter("devkey", "right-secret-padding-to-32-chars-xx")
	tok, _ := m.RoomToken("u", "n", "r", time.Hour)
	_, err := jwt.Parse(tok, func(*jwt.Token) (any, error) { return []byte("wrong-secret-padding-to-32-charssss"), nil })
	if err == nil {
		t.Error("expected verification failure with wrong secret")
	}
}
