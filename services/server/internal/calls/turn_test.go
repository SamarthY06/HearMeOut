package calls

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTurnCredentials_Correctness(t *testing.T) {
	secret := "turn-shared-secret"
	sessionID := "9a3b"
	exp := time.Unix(1733400000, 0)

	username, credential := turnCredentials(secret, sessionID, exp)

	if username != "1733400000:9a3b" {
		t.Errorf("username = %q, want 1733400000:9a3b", username)
	}
	// independently recompute the expected HMAC-SHA1
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(username))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if credential != want {
		t.Errorf("credential = %q, want %q", credential, want)
	}
	// credential decodes to a 20-byte SHA1 digest
	raw, err := base64.StdEncoding.DecodeString(credential)
	if err != nil || len(raw) != 20 {
		t.Errorf("credential not valid base64 sha1: err=%v len=%d", err, len(raw))
	}
}

func TestTurnCredentials_VaryBySecretAndSession(t *testing.T) {
	exp := time.Unix(1733400000, 0)
	_, c1 := turnCredentials("a", "s1", exp)
	_, c2 := turnCredentials("b", "s1", exp)
	_, c3 := turnCredentials("a", "s2", exp)
	if c1 == c2 {
		t.Error("credential should change with secret")
	}
	if c1 == c3 {
		t.Error("credential should change with session id")
	}
}

func TestBuildICEServers_RelayTransports(t *testing.T) {
	exp := time.Unix(1733400000, 0)
	ice := buildICEServers("turn.hearmeout.app", "secret", "9a3", exp)
	if len(ice.URLs) != 3 {
		t.Fatalf("expected 3 transports, got %d", len(ice.URLs))
	}
	joined := strings.Join(ice.URLs, " ")
	for _, want := range []string{"transport=udp", "transport=tcp", "turns:turn.hearmeout.app:443"} {
		if !strings.Contains(joined, want) {
			t.Errorf("ICE urls missing %q: %v", want, ice.URLs)
		}
	}
	if ice.Username != fmt.Sprintf("%d:9a3", exp.Unix()) {
		t.Errorf("unexpected username %q", ice.Username)
	}
}
