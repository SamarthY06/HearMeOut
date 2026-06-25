package events

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
)

// Requires a live Centrifugo. Skipped unless HMO_TEST_CENTRIFUGO_API_URL is set
// (e.g. http://localhost:8000/api). API key defaults to "devapikey".

func TestPublishAndHistory(t *testing.T) {
	base := os.Getenv("HMO_TEST_CENTRIFUGO_API_URL")
	if base == "" {
		t.Skip("integration test: set HMO_TEST_CENTRIFUGO_API_URL")
	}
	key := os.Getenv("HMO_TEST_CENTRIFUGO_API_KEY")
	if key == "" {
		key = "devapikey"
	}
	c := New(base, key)
	ctx := context.Background()
	// session: namespace has history enabled in our config.
	channel := "session:" + uuid.NewString()

	payload, _ := json.Marshal(map[string]any{"type": "message", "body": "hi there"})
	if err := c.Publish(ctx, channel, payload); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	pubs, err := c.History(ctx, channel, 10)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(pubs) != 1 {
		t.Fatalf("history len = %d, want 1", len(pubs))
	}
	var got map[string]any
	if err := json.Unmarshal(pubs[0].Data, &got); err != nil {
		t.Fatalf("unmarshal data: %v", err)
	}
	if got["body"] != "hi there" {
		t.Errorf("body = %v, want 'hi there'", got["body"])
	}
}

func TestPublish_BadKey(t *testing.T) {
	base := os.Getenv("HMO_TEST_CENTRIFUGO_API_URL")
	if base == "" {
		t.Skip("integration test: set HMO_TEST_CENTRIFUGO_API_URL")
	}
	c := New(base, "wrong-key")
	err := c.Publish(context.Background(), "session:"+uuid.NewString(), json.RawMessage(`{"a":1}`))
	if err == nil {
		t.Error("expected error publishing with a bad api key")
	}
}
