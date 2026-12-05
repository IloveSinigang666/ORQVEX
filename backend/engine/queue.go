// Queue is the execution-dispatch abstraction (locked rule: no Redis on the
// desktop). The lab runs it on Redis Streams consumer groups; the desktop
// runs an in-process channel - single-user desktop needs no consumer groups.
// Executor semantics (retries with exponential backoff + jitter, per-node
// timeouts, cancellation, lease-based recovery) live in the Engine and are
// identical for both.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Queue dispatches execution ids to workers.
//
// Enqueue dispatches one execution id. Consume blocks until ctx ends,
// invoking handle for every dequeued execution; handle runs the execution
// to a terminal state (for Redis this is the window between XREADGROUP and
// XACK, preserving ack-after-run semantics). Implementations must be safe
// for concurrent Consume calls.
type Queue interface {
	Enqueue(ctx context.Context, execID uuid.UUID) error
	Consume(ctx context.Context, handle func(ctx context.Context, execID uuid.UUID))
}

// ---- Redis Streams (lab) ----

// RedisQueue dispatches executions through a Redis Streams consumer group.
// Behavior is byte-identical to the pre-abstraction worker: group creation
// is idempotent, messages are read with BLOCK, and the message is acked
// only after handle returns (a crash leaves it pending - recovery is the
// DB-lease sweep, exactly as before).
type RedisQueue struct {
	rdb       *redis.Client
	log       *slog.Logger
	consumers atomic.Int64
}

// NewRedisQueue returns the Redis Streams queue.
func NewRedisQueue(rdb *redis.Client, log *slog.Logger) *RedisQueue {
	return &RedisQueue{rdb: rdb, log: log}
}

var _ Queue = (*RedisQueue)(nil)

// Enqueue pushes an execution id onto the stream.
func (q *RedisQueue) Enqueue(ctx context.Context, execID uuid.UUID) error {
	return q.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: streamName,
		Values: map[string]any{"execution_id": execID.String()},
	}).Err()
}

// Consume reads from the stream and runs executions to completion.
func (q *RedisQueue) Consume(ctx context.Context, handle func(ctx context.Context, execID uuid.UUID)) {
	// Ensure the consumer group exists (idempotent).
	if err := q.rdb.XGroupCreateMkStream(ctx, streamName, groupName, "0").Err(); err != nil {
		if !isBusyGroupErr(err) {
			q.log.Error("create consumer group", "err", err)
		}
	}
	consumer := fmt.Sprintf("%s-%d", consumerName, q.consumers.Add(1))
	for {
		res, err := q.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    groupName,
			Consumer: consumer,
			Streams:  []string{streamName, ">"},
			Count:    1,
			Block:    2 * time.Second,
		}).Result()
		if err != nil {
			if err == redis.Nil || ctx.Err() != nil {
				if ctx.Err() != nil {
					return
				}
				continue
			}
			q.log.Error("xreadgroup", "err", err)
			time.Sleep(time.Second)
			continue
		}
		for _, stream := range res {
			for _, msg := range stream.Messages {
				execIDStr, ok := msg.Values["execution_id"].(string)
				if !ok {
					_ = q.rdb.XAck(ctx, streamName, groupName, msg.ID).Err()
					continue
				}
				execID, err := uuid.Parse(execIDStr)
				if err != nil {
					_ = q.rdb.XAck(ctx, streamName, groupName, msg.ID).Err()
					continue
				}
				handle(ctx, execID)
				_ = q.rdb.XAck(ctx, streamName, groupName, msg.ID).Err()
			}
		}
	}
}

func isBusyGroupErr(err error) bool {
	return err != nil && (err.Error() == "BUSYGROUP Consumer Group name already exists")
}

// ---- in-process channel (desktop) ----

// MemoryQueue dispatches executions through a buffered channel. No consumer
// groups, no persistence: items still queued at shutdown stay `queued` in
// the database and are re-dispatched on the next boot via
// Worker.RequeueQueued - the in-process form of resume-on-restart. Zero
// duplicate node effects are guaranteed by the engine's lease claim +
// markNodesFromHistory, identical to the Redis path.
type MemoryQueue struct {
	ch     chan uuid.UUID
	mu     sync.RWMutex
	closed bool
}

// NewMemoryQueue returns the in-process queue.
func NewMemoryQueue() *MemoryQueue {
	return &MemoryQueue{ch: make(chan uuid.UUID, 1024)}
}

var _ Queue = (*MemoryQueue)(nil)

// Enqueue buffers an execution id.
func (q *MemoryQueue) Enqueue(_ context.Context, execID uuid.UUID) error {
	q.mu.RLock()
	defer q.mu.RUnlock()
	if q.closed {
		return errors.New("memory queue closed")
	}
	select {
	case q.ch <- execID:
		return nil
	default:
		return errors.New("memory queue full")
	}
}

// Consume delivers queued execution ids until ctx ends.
func (q *MemoryQueue) Consume(ctx context.Context, handle func(ctx context.Context, execID uuid.UUID)) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-q.ch:
			if id == uuid.Nil {
				continue // defensive: never dispatch a nil id
			}
			handle(ctx, id)
		}
	}
}
