// Package queue is a durable, horizontally-scalable work queue over Redis
// Streams + consumer groups. It backs all async/off-hot-path work (moderation,
// payouts, recompute, reminders): producers Enqueue in sub-millisecond, and a
// pool of stateless workers Run consumer loops that scale out by adding
// processes. Delivery is at-least-once; handlers must be idempotent.
//
// Reliability:
//   - bounded stream length (approx MAXLEN) bounds memory under backpressure,
//   - failed/abandoned messages are reclaimed (XAUTOCLAIM) so a dead worker
//     never strands work,
//   - messages exceeding MaxRetries are moved to a dead-letter stream and acked,
//     so one poison payload can't wedge the queue.
package queue

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Handler processes one message. Returning nil acks it; returning an error
// leaves it pending for reclaim/retry. Handlers MUST be idempotent.
type Handler func(ctx context.Context, m Message) error

// Message is one delivered work item.
type Message struct {
	ID         string            // stream entry id
	Values     map[string]string // payload fields
	Deliveries int64             // delivery attempts so far (>=1)
}

// Options tune a queue. Zero values fall back to sensible defaults.
type Options struct {
	MaxLen     int64         // approx cap on stream length (default 100000)
	Batch      int64         // messages per read (default 16)
	Block      time.Duration // blocking read wait (default 2s)
	MinIdle    time.Duration // idle time before a pending msg is reclaimable (default 30s)
	MaxRetries int64         // deliveries before dead-lettering (default 5)
}

// Queue is a producer+consumer bound to one stream and consumer group.
type Queue struct {
	rdb        redis.UniversalClient
	stream     string
	group      string
	dead       string
	maxLen     int64
	batch      int64
	block      time.Duration
	minIdle    time.Duration
	maxRetries int64
}

// New builds a queue for the given stream/group. opts is optional.
func New(rdb redis.UniversalClient, stream, group string, opts *Options) *Queue {
	q := &Queue{
		rdb:        rdb,
		stream:     stream,
		group:      group,
		dead:       stream + ":dead",
		maxLen:     100000,
		batch:      16,
		block:      2 * time.Second,
		minIdle:    30 * time.Second,
		maxRetries: 5,
	}
	if opts != nil {
		if opts.MaxLen > 0 {
			q.maxLen = opts.MaxLen
		}
		if opts.Batch > 0 {
			q.batch = opts.Batch
		}
		if opts.Block > 0 {
			q.block = opts.Block
		}
		if opts.MinIdle > 0 {
			q.minIdle = opts.MinIdle
		}
		if opts.MaxRetries > 0 {
			q.maxRetries = opts.MaxRetries
		}
	}
	return q
}

// Enqueue appends a work item. Sub-millisecond; safe on the hot path. The stream
// is trimmed to an approximate MaxLen to bound memory.
func (q *Queue) Enqueue(ctx context.Context, fields map[string]string) (string, error) {
	values := make(map[string]any, len(fields))
	for k, v := range fields {
		values[k] = v
	}
	return q.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: q.stream,
		MaxLen: q.maxLen,
		Approx: true,
		Values: values,
	}).Result()
}

// EnsureGroup creates the consumer group (and stream) if absent. Idempotent.
func (q *Queue) EnsureGroup(ctx context.Context) error {
	err := q.rdb.XGroupCreateMkStream(ctx, q.stream, q.group, "0").Err()
	if err != nil && !isBusyGroup(err) {
		return err
	}
	return nil
}

// Run consumes the stream with the given consumer name until ctx is cancelled.
// Each iteration first reclaims abandoned/failed messages, then reads new ones.
func (q *Queue) Run(ctx context.Context, consumer string, h Handler) error {
	if err := q.EnsureGroup(ctx); err != nil {
		return err
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// 1. Reclaim messages idle longer than MinIdle (failed here or stranded by
		//    a dead worker) and reprocess / dead-letter them.
		q.reclaim(ctx, consumer, h)

		// 2. Read fresh messages, blocking briefly so the loop is cheap when idle.
		res, err := q.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    q.group,
			Consumer: consumer,
			Streams:  []string{q.stream, ">"},
			Count:    q.batch,
			Block:    q.block,
		}).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) || ctx.Err() != nil {
				continue
			}
			// The group vanished (Redis FLUSHDB / failover / restart on a
			// non-persisted stream). Recreate it and keep going — workers must
			// self-heal, not spin forever.
			if isNoGroup(err) {
				_ = q.EnsureGroup(ctx)
				continue
			}
			// Other transient Redis error: back off briefly rather than hot-loop.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		for _, stream := range res {
			for _, msg := range stream.Messages {
				q.process(ctx, consumer, Message{ID: msg.ID, Values: toStringMap(msg.Values), Deliveries: 1}, h)
			}
		}
	}
}

// process runs the handler and acks on success; on failure it leaves the message
// pending (reclaim will retry it).
func (q *Queue) process(ctx context.Context, _ string, m Message, h Handler) {
	if err := h(ctx, m); err != nil {
		return // leave pending; reclaim handles retry/dead-letter
	}
	_ = q.rdb.XAck(ctx, q.stream, q.group, m.ID).Err()
}

// reclaim picks up pending messages idle > MinIdle. Those past MaxRetries are
// dead-lettered; the rest are retried by this consumer.
func (q *Queue) reclaim(ctx context.Context, consumer string, h Handler) {
	msgs, _, err := q.rdb.XAutoClaim(ctx, &redis.XAutoClaimArgs{
		Stream:   q.stream,
		Group:    q.group,
		Consumer: consumer,
		MinIdle:  q.minIdle,
		Start:    "0",
		Count:    q.batch,
	}).Result()
	if err != nil || len(msgs) == 0 {
		return
	}
	// Delivery counts for the claimed ids (XPENDING gives RetryCount).
	deliveries := q.deliveryCounts(ctx, msgs)
	for _, msg := range msgs {
		d := deliveries[msg.ID]
		if d > q.maxRetries {
			q.deadLetter(ctx, msg, d)
			continue
		}
		q.process(ctx, consumer, Message{ID: msg.ID, Values: toStringMap(msg.Values), Deliveries: d}, h)
	}
}

func (q *Queue) deliveryCounts(ctx context.Context, msgs []redis.XMessage) map[string]int64 {
	out := make(map[string]int64, len(msgs))
	pend, err := q.rdb.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: q.stream,
		Group:  q.group,
		Start:  "-",
		End:    "+",
		Count:  int64(len(msgs)) + 8,
	}).Result()
	if err != nil {
		// Best-effort: assume one delivery so we still retry (never lose work).
		for _, m := range msgs {
			out[m.ID] = 1
		}
		return out
	}
	for _, p := range pend {
		out[p.ID] = p.RetryCount
	}
	for _, m := range msgs {
		if _, ok := out[m.ID]; !ok {
			out[m.ID] = 1
		}
	}
	return out
}

// deadLetter moves a poison message to the dead-letter stream and acks it so it
// stops blocking the group.
func (q *Queue) deadLetter(ctx context.Context, msg redis.XMessage, deliveries int64) {
	values := toAnyMap(msg.Values)
	values["_orig_id"] = msg.ID
	values["_deliveries"] = deliveries
	_ = q.rdb.XAdd(ctx, &redis.XAddArgs{Stream: q.dead, MaxLen: q.maxLen, Approx: true, Values: values}).Err()
	_ = q.rdb.XAck(ctx, q.stream, q.group, msg.ID).Err()
}

// Depth returns the number of undelivered+pending entries (for lag monitoring).
func (q *Queue) Depth(ctx context.Context) (int64, error) {
	return q.rdb.XLen(ctx, q.stream).Result()
}

func isBusyGroup(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "BUSYGROUP")
}

// isNoGroup reports a missing stream/group (e.g. after FLUSHDB or a Redis
// restart), which a worker recovers from by recreating the group.
func isNoGroup(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "NOGROUP")
}

func toStringMap(in map[string]any) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

func toAnyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+2)
	for k, v := range in {
		out[k] = v
	}
	return out
}
