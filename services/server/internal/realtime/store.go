package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Chat messages are ephemeral: capped to the most recent N and auto-expired.
const (
	chatHistoryCap = 50
	chatTTL        = time.Hour
)

func chatKey(sessionID uuid.UUID) string { return "hmo:chat:{" + sessionID.String() + "}" }

// ChatStore persists ephemeral chat messages in Redis.
type ChatStore struct {
	rdb redis.UniversalClient
}

// NewChatStore builds a ChatStore.
func NewChatStore(rdb redis.UniversalClient) *ChatStore { return &ChatStore{rdb: rdb} }

// Append stores a serialized message, trims to the cap, and refreshes the TTL.
func (s *ChatStore) Append(ctx context.Context, sessionID uuid.UUID, msg []byte) error {
	key := chatKey(sessionID)
	pipe := s.rdb.TxPipeline()
	pipe.RPush(ctx, key, msg)
	pipe.LTrim(ctx, key, -chatHistoryCap, -1)
	pipe.Expire(ctx, key, chatTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("store: append: %w", err)
	}
	return nil
}

// History returns up to limit recent messages (oldest first).
func (s *ChatStore) History(ctx context.Context, sessionID uuid.UUID, limit int) ([][]byte, error) {
	if limit <= 0 || limit > chatHistoryCap {
		limit = chatHistoryCap
	}
	vals, err := s.rdb.LRange(ctx, chatKey(sessionID), int64(-limit), -1).Result()
	if err != nil {
		return nil, fmt.Errorf("store: history: %w", err)
	}
	out := make([][]byte, len(vals))
	for i, v := range vals {
		out[i] = []byte(v)
	}
	return out, nil
}

// RecentBodies returns up to limit recent message bodies (oldest first) for a
// session, excluding excludeID — the moderation context window so the scanner
// can catch intent/PII that spans messages.
func (s *ChatStore) RecentBodies(ctx context.Context, sessionID, excludeID uuid.UUID, limit int) []string {
	raws, err := s.History(ctx, sessionID, limit+1)
	if err != nil {
		return nil
	}
	exclude := excludeID.String()
	out := make([]string, 0, len(raws))
	for _, r := range raws {
		var m Message
		if json.Unmarshal(r, &m) != nil {
			continue
		}
		if m.ID == exclude || m.Body == "" {
			continue
		}
		out = append(out, m.Body)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// Clear deletes a session's chat history (called on session end + grace).
func (s *ChatStore) Clear(ctx context.Context, sessionID uuid.UUID) error {
	return s.rdb.Del(ctx, chatKey(sessionID)).Err()
}
