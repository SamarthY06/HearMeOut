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

func TestRoomToken_NoAgentDispatch(t *testing.T) {
	m := NewLiveKitMinter("devkey", "devsecret0000000000000000000000000000")
	tok, err := m.RoomToken("u", "n", "r", time.Hour)
	if err != nil {
		t.Fatalf("RoomToken: %v", err)
	}
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(tok, claims, func(*jwt.Token) (any, error) {
		return []byte("devsecret0000000000000000000000000000"), nil
	}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	// A plain (human) call token must never carry an agent dispatch, so the AI
	// companion is never dispatched into a human call room.
	if _, ok := claims["roomConfig"]; ok {
		t.Errorf("plain RoomToken must not include roomConfig: %v", claims["roomConfig"])
	}
}

func TestRoomTokenWithAgent_DispatchesNamedAgent(t *testing.T) {
	secret := "devsecret0000000000000000000000000000"
	m := NewLiveKitMinter("devkey", secret)
	tok, err := m.RoomTokenWithAgent("user-uuid", "Calm River 1", "session-uuid", "companion", time.Hour)
	if err != nil {
		t.Fatalf("RoomTokenWithAgent: %v", err)
	}
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(tok, claims, func(*jwt.Token) (any, error) {
		return []byte(secret), nil
	}); err != nil {
		t.Fatalf("parse: %v", err)
	}
	rc, ok := claims["roomConfig"].(map[string]any)
	if !ok {
		t.Fatalf("roomConfig missing or wrong type: %v", claims["roomConfig"])
	}
	agents, ok := rc["agents"].([]any)
	if !ok || len(agents) != 1 {
		t.Fatalf("roomConfig.agents wrong: %v", rc["agents"])
	}
	a, _ := agents[0].(map[string]any)
	if a["agentName"] != "companion" {
		t.Errorf("agentName = %v, want companion", a["agentName"])
	}
	// The join grant must still be intact alongside the dispatch.
	video, _ := claims["video"].(map[string]any)
	if video["room"] != "session-uuid" || video["roomJoin"] != true {
		t.Errorf("video grant broken: %v", claims["video"])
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
