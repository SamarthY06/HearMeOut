package calls

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

// Proves our self-minted LiveKit tokens are wire-compatible with a real
// LiveKit server: we mint an admin (roomList) token and call the RoomService
// ListRooms API. A 200 means LiveKit accepted our signing - so join tokens
// (same key/secret, different grant) will be accepted too.
//
// Skipped unless HMO_TEST_LIVEKIT_URL is set (e.g. http://localhost:7880).
func TestLiveKit_AcceptsOurSigning(t *testing.T) {
	base := os.Getenv("HMO_TEST_LIVEKIT_URL")
	if base == "" {
		t.Skip("integration test: set HMO_TEST_LIVEKIT_URL")
	}
	key := envOr("HMO_TEST_LIVEKIT_API_KEY", "devkey")
	secret := envOr("HMO_TEST_LIVEKIT_API_SECRET", "devsecret0000000000000000000000000000")

	m := NewLiveKitMinter(key, secret)
	adminTok, err := m.mint("server", "", videoGrant{RoomList: true}, nil, time.Minute)
	if err != nil {
		t.Fatalf("mint admin token: %v", err)
	}

	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost,
		base+"/twirp/livekit.RoomService/ListRooms", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+adminTok)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("ListRooms request: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ListRooms status = %d (token rejected?), body: %s", resp.StatusCode, body)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
