// Worker infrastructure: Redis Streams consumer group, per-worker goroutine
// pool, lease-based crash recovery sweep, and the cron scheduler.
package engine

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/robfig/cron/v3"
)

const (
	streamName   = "soar:executions"
	groupName    = "workers"
	consumerName = "worker-1"
)

type Worker struct {
	engine *Engine
	rdb    *redis.Client
	log    *slog.Logger
}

func NewWorker(engine *Engine, rdb *redis.Client, log *slog.Logger) *Worker {
	return &Worker{engine: engine, rdb: rdb, log: log}
}

// Start launches the recovery sweep, scheduler and stream consumer until ctx ends.
func (w *Worker) Start(ctx context.Context) {
	// Ensure the consumer group exists (idempotent).
	if err := w.rdb.XGroupCreateMkStream(ctx, streamName, groupName, "0").Err(); err != nil {
		if !isBusyGroupErr(err) {
			w.log.Error("create consumer group", "err", err)
		}
	}

	// Recovery sweep: orphaned running executions (crashed worker) go back to queued.
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				n, err := w.engine.RecoverySweep(ctx)
				if err != nil {
					w.log.Error("recovery sweep", "err", err)
					continue
				}
				if n > 0 {
					w.log.Warn("recovered orphaned executions", "count", n)
					w.requeueRecovered(ctx)
				}
				// Approval expiry: overdue gates fail their runs + escalate.
				if expired, err := w.engine.ExpireApprovals(ctx); err != nil {
					w.log.Error("approval expiry sweep", "err", err)
				} else if expired > 0 {
					w.log.Warn("expired approvals", "count", expired)
				}
			}
		}
	}()

	// Scheduler: fire due cron jobs.
	go w.runScheduler(ctx)

	// Consumer: dispatch queued executions from the stream.
	for i := 0; i < 4; i++ {
		go w.consume(ctx, i)
	}
	w.log.Info("workers started", "consumers", 4)
}

func isBusyGroupErr(err error) bool {
	return err != nil && (err.Error() == "BUSYGROUP Consumer Group name already exists")
}

func (w *Worker) requeueRecovered(ctx context.Context) {
	ids, err := w.engine.store.ListQueuedExecutions(ctx)
	if err != nil {
		return
	}
	for _, id := range ids {
		w.Enqueue(ctx, id)
	}
}

// Enqueue pushes an execution id onto the stream.
func (w *Worker) Enqueue(ctx context.Context, execID uuid.UUID) error {
	return w.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: streamName,
		Values: map[string]any{"execution_id": execID.String()},
	}).Err()
}

// consume reads from the stream and runs executions to completion.
func (w *Worker) consume(ctx context.Context, consumerIdx int) {
	consumer := fmt.Sprintf("%s-%d", consumerName, consumerIdx)
	for {
		res, err := w.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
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
			w.log.Error("xreadgroup", "err", err)
			time.Sleep(time.Second)
			continue
		}
		for _, stream := range res {
			for _, msg := range stream.Messages {
				execIDStr, ok := msg.Values["execution_id"].(string)
				if !ok {
					_ = w.rdb.XAck(ctx, streamName, groupName, msg.ID).Err()
					continue
				}
				execID, err := uuid.Parse(execIDStr)
				if err != nil {
					_ = w.rdb.XAck(ctx, streamName, groupName, msg.ID).Err()
					continue
				}
				w.log.Info("worker picked up execution", "exec", execID, "consumer", consumer)
				final, runErr := w.engine.Run(ctx, execID)
				if runErr != nil {
					w.log.Error("execution failed to run", "exec", execID, "err", runErr)
				} else {
					w.log.Info("execution finished", "exec", execID, "status", final)
				}
				_ = w.rdb.XAck(ctx, streamName, groupName, msg.ID).Err()
			}
		}
	}
}

// runScheduler ticks every minute, claims due scheduled jobs, and enqueues runs.
func (w *Worker) runScheduler(ctx context.Context) {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			jobs, err := w.engine.store.ListDueScheduledJobs(ctx)
			if err != nil {
				w.log.Error("scheduler query", "err", err)
				continue
			}

			now := time.Now().UTC().Truncate(time.Minute)
			for _, j := range jobs {
				sched, err := parser.Parse(j.Cron)
				if err != nil {
					w.log.Error("bad cron", "job", j.Name, "cron", j.Cron, "err", err)
					continue
				}
				next := sched.Next(now.Add(-time.Minute))
				if !next.Equal(now) && next.After(now) {
					continue // not due this minute
				}
				// Claim the job row so multiple workers don't double-fire.
				claimed, err := w.engine.store.ClaimScheduledJob(ctx, j.ID)
				if err != nil || !claimed {
					continue
				}
				// Latest enabled version.
				versionID, err := w.engine.store.LatestEnabledVersion(ctx, j.PlaybookID)
				if err != nil {
					_ = w.engine.store.MarkScheduledJobFailed(ctx, j.ID)
					continue
				}
				execID, err := w.engine.CreateExecution(ctx, j.PlaybookID, versionID, "schedule", j.Name, nil, map[string]any{})
				if err != nil {
					w.log.Error("schedule create execution", "err", err)
					continue
				}
				if err := w.Enqueue(ctx, execID); err != nil {
					w.log.Error("schedule enqueue", "err", err)
					continue
				}
				w.log.Info("scheduled job fired", "job", j.Name, "exec", execID)
			}
		}
	}
}
