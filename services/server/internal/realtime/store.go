package realtime

import (
	"context"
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

// Clear deletes a session's chat history (called on session end + grace).
func (s *ChatStore) Clear(ctx context.Context, sessionID uuid.UUID) error {
	return s.rdb.Del(ctx, chatKey(sessionID)).Err()
}
