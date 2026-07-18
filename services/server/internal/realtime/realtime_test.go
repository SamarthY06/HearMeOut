package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("HMO_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("integration test: set HMO_TEST_REDIS_ADDR")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	if err := rdb.FlushDB(context.Background()).Err(); err != nil {
		t.Fatalf("flush: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

// fakePublisher records published messages instead of hitting Centrifugo.
type fakePublisher struct {
	mu        sync.Mutex
	published []struct {
		Channel string
		Data    json.RawMessage
	}
}

func (f *fakePublisher) Publish(_ context.Context, channel string, data json.RawMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.published = append(f.published, struct {
		Channel string
		Data    json.RawMessage
	}{channel, data})
	return nil
}

func (f *fakePublisher) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.published) }

func (f *fakePublisher) lastChannel() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.published) == 0 {
		return ""
	}
	return f.published[len(f.published)-1].Channel
}

func memberOf(seeker, listener uuid.UUID) MembershipFunc {
	return func(_ context.Context, _ uuid.UUID) (uuid.UUID, uuid.UUID, error) {
		return seeker, listener, nil
	}
}

func TestStore_AppendHistoryCapTTL(t *testing.T) {
	rdb := testRedis(t)
	store := NewChatStore(rdb)
	ctx := context.Background()
	sid := uuid.New()

	for i := 0; i < chatHistoryCap+10; i++ {
		if err := store.Append(ctx, sid, []byte(fmt.Sprintf(`{"n":%d}`, i))); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	hist, err := store.History(ctx, sid, 1000)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(hist) != chatHistoryCap {
		t.Errorf("history len = %d, want cap %d", len(hist), chatHistoryCap)
	}
	// oldest trimmed: first remaining should be n=10
	if string(hist[0]) != `{"n":10}` {
		t.Errorf("oldest = %s, want {\"n\":10}", hist[0])
	}
	// TTL set
	ttl, _ := rdb.TTL(ctx, chatKey(sid)).Result()
	if ttl <= 0 || ttl > chatTTL {
		t.Errorf("ttl = %v, want (0, %v]", ttl, chatTTL)
	}
	// clear
	if err := store.Clear(ctx, sid); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if h, _ := store.History(ctx, sid, 10); len(h) != 0 {
		t.Errorf("after clear len = %d, want 0", len(h))
	}
}

type fakeEngager struct{ calls [][2]uuid.UUID }

func (f *fakeEngager) MarkEngaged(_ context.Context, sessionID, accountID uuid.UUID) {
	f.calls = append(f.calls, [2]uuid.UUID{sessionID, accountID})
}

// Sending a message records engagement for the sender (the session service then
// keeps only the listener's). A rejected (non-member) send must not.
func TestService_MarksEngagementOnSend(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	svc := NewService(NewTokenMinter("s"), NewChatStore(rdb), &fakePublisher{}, memberOf(seeker, listener))
	eng := &fakeEngager{}
	svc.SetEngagement(eng)
	ctx := context.Background()
	sid := uuid.New()

	if _, err := svc.SendMessage(ctx, sid, listener, "L", "hi there", "c1"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(eng.calls) != 1 || eng.calls[0] != [2]uuid.UUID{sid, listener} {
		t.Fatalf("engage calls = %v, want one (sid, listener)", eng.calls)
	}

	eng.calls = nil
	if _, err := svc.SendMessage(ctx, sid, uuid.New(), "x", "hi", ""); err != ErrNotMember {
		t.Fatalf("non-member send = %v, want ErrNotMember", err)
	}
	if len(eng.calls) != 0 {
		t.Errorf("rejected send should not engage, got %v", eng.calls)
	}
}

func TestService_SendAndHistory(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	pub := &fakePublisher{}
	svc := NewService(NewTokenMinter("s"), NewChatStore(rdb), pub, memberOf(seeker, listener))
	ctx := context.Background()
	sid := uuid.New()

	// member can send
	msg, err := svc.SendMessage(ctx, sid, seeker, "Calm River 1", "  hello there  ", "c1")
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if msg.Body != "hello there" {
		t.Errorf("body = %q, want trimmed 'hello there'", msg.Body)
	}
	if msg.Type != "message" || msg.SenderID != seeker.String() {
		t.Errorf("unexpected message: %+v", msg)
	}
	// Two publishes per send now: the message on session:<id>, plus a per-
	// conversation "presence" event (sender active/last-seen) from
	// publishSenderPresence.
	if pub.count() != 2 {
		t.Errorf("publish count = %d, want 2 (message + sender presence)", pub.count())
	}

	// empty body rejected
	if _, err := svc.SendMessage(ctx, sid, seeker, "a", "   ", ""); err != ErrEmptyBody {
		t.Errorf("empty body err = %v, want ErrEmptyBody", err)
	}

	// non-member cannot send
	stranger := uuid.New()
	if _, err := svc.SendMessage(ctx, sid, stranger, "a", "hi", ""); err != ErrNotMember {
		t.Errorf("stranger send err = %v, want ErrNotMember", err)
	}

	// member reads history
	hist, err := svc.History(ctx, sid, listener, 50)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(hist) != 1 || hist[0].Body != "hello there" {
		t.Errorf("history = %+v, want one 'hello there'", hist)
	}

	// non-member cannot read history
	if _, err := svc.History(ctx, sid, stranger, 50); err != ErrNotMember {
		t.Errorf("stranger history err = %v, want ErrNotMember", err)
	}
}

// failPublisher always errors, standing in for an unreachable/misconfigured
// Centrifugo.
type failPublisher struct{}

func (failPublisher) Publish(_ context.Context, _ string, _ json.RawMessage) error {
	return errors.New("centrifugo unreachable: connection refused")
}

// A live fan-out failure must NOT fail the send: the message is already stored
// in Redis history (and durably persisted), so the peer reconciles via history.
// Regression for the prod bug where a Centrifugo outage 500'd every send even
// though the message was saved.
func TestService_SendSucceedsWhenPublishFails(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	svc := NewService(NewTokenMinter("s"), NewChatStore(rdb), failPublisher{}, memberOf(seeker, listener))
	ctx := context.Background()
	sid := uuid.New()

	msg, err := svc.SendMessage(ctx, sid, seeker, "Calm River", "hello there", "c1")
	if err != nil {
		t.Fatalf("send must not fail on publish error, got: %v", err)
	}
	if msg.ID == "" || msg.Body != "hello there" {
		t.Fatalf("unexpected message: %+v", msg)
	}
	// Message is in history despite the publish failure, so the peer still sees it.
	hist, err := svc.History(ctx, sid, listener, 50)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(hist) != 1 || hist[0].Body != "hello there" {
		t.Fatalf("history = %+v, want one 'hello there'", hist)
	}
}

func TestService_AuthorizeChannel(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	svc := NewService(NewTokenMinter("s"), NewChatStore(rdb), &fakePublisher{}, memberOf(seeker, listener))
	ctx := context.Background()
	sid := uuid.New()
	stranger := uuid.New()

	cases := []struct {
		name    string
		user    uuid.UUID
		channel string
		wantErr error
	}{
		{"own user channel", seeker, "user:" + seeker.String(), nil},
		{"other user channel", seeker, "user:" + listener.String(), ErrForbiddenChannel},
		{"presence listeners", seeker, "presence:listeners", nil},
		{"presence other", seeker, "presence:others", ErrInvalidChannel},
		{"session member", listener, "session:" + sid.String(), nil},
		{"session non-member", stranger, "session:" + sid.String(), ErrNotMember},
		{"session bad uuid", seeker, "session:not-a-uuid", ErrInvalidChannel},
		{"no colon", seeker, "garbage", ErrInvalidChannel},
		{"unknown ns", seeker, "admin:all", ErrInvalidChannel},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.SubscriptionToken(ctx, tc.user, tc.channel)
			if err != tc.wantErr {
				t.Errorf("SubscriptionToken(%s) err = %v, want %v", tc.channel, err, tc.wantErr)
			}
		})
	}
}

func TestService_SessionNotFound(t *testing.T) {
	rdb := testRedis(t)
	notFound := MembershipFunc(func(context.Context, uuid.UUID) (uuid.UUID, uuid.UUID, error) {
		return uuid.Nil, uuid.Nil, ErrSessionNotFound
	})
	svc := NewService(NewTokenMinter("s"), NewChatStore(rdb), &fakePublisher{}, notFound)
	if _, err := svc.SubscriptionToken(context.Background(), uuid.New(), "session:"+uuid.NewString()); err != ErrSessionNotFound {
		t.Errorf("err = %v, want ErrSessionNotFound", err)
	}
}

func TestService_TimeInjection(t *testing.T) {
	rdb := testRedis(t)
	seeker, listener := uuid.New(), uuid.New()
	svc := NewService(NewTokenMinter("s"), NewChatStore(rdb), &fakePublisher{}, memberOf(seeker, listener))
	fixed := time.UnixMilli(1700000000000)
	svc.now = func() time.Time { return fixed }
	msg, err := svc.SendMessage(context.Background(), uuid.New(), seeker, "A", "hi", "")
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if msg.TS != fixed.UnixMilli() {
		t.Errorf("ts = %d, want %d", msg.TS, fixed.UnixMilli())
	}
}
