package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestIssueAndParse(t *testing.T) {
	ti := NewTokenIssuer("k")
	id := uuid.New()
	pair, err := ti.Issue(id, "seeker", "Calm River 42")
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	claims, err := ti.Parse(pair.AccessToken, AccessToken)
	if err != nil {
		t.Fatalf("Parse access: %v", err)
	}
	if claims.Subject != id.String() {
		t.Errorf("subject = %s, want %s", claims.Subject, id)
	}
	if claims.Role != "seeker" || claims.Alias != "Calm River 42" {
		t.Errorf("claims role/alias mismatch: %+v", claims)
	}
}

func TestParse_WrongType(t *testing.T) {
	ti := NewTokenIssuer("k")
	pair, _ := ti.Issue(uuid.New(), "seeker", "x")
	if _, err := ti.Parse(pair.AccessToken, RefreshToken); err == nil {
		t.Error("expected error parsing access token as refresh")
	}
	if _, err := ti.Parse(pair.RefreshToken, AccessToken); err == nil {
		t.Error("expected error parsing refresh token as access")
	}
}

func TestParse_WrongKey(t *testing.T) {
	a := NewTokenIssuer("key-a")
	b := NewTokenIssuer("key-b")
	pair, _ := a.Issue(uuid.New(), "seeker", "x")
	if _, err := b.Parse(pair.AccessToken, AccessToken); err == nil {
		t.Error("expected error parsing token signed with different key")
	}
}

func TestParse_Expired(t *testing.T) {
	ti := NewTokenIssuer("k")
	past := time.Now().Add(-2 * time.Hour)
	ti.now = func() time.Time { return past }
	pair, _ := ti.Issue(uuid.New(), "seeker", "x")
	// restore clock to now; the access token (15m TTL from 2h ago) is expired
	ti.now = time.Now
	if _, err := ti.Parse(pair.AccessToken, AccessToken); err == nil {
		t.Error("expected expired token to fail parsing")
	}
}

func TestParse_Garbage(t *testing.T) {
	ti := NewTokenIssuer("k")
	if _, err := ti.Parse("not-a-jwt", AccessToken); err == nil {
		t.Error("expected error for garbage token")
	}
}
