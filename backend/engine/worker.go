// Worker infrastructure: queue consumers, lease-based crash recovery sweep,
// and the cron scheduler. The queue abstraction (Queue) keeps the executor
// semantics identical between the Redis Streams lab and the in-process
// desktop queue.
package engine

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
)

const (
	streamName   = "soar:executions"
	groupName    = "workers"
	consumerName = "worker-1"
)

type Worker struct {
	engine *Engine
	queue  Queue
	log    *slog.Logger
}

func NewWorker(engine *Engine, queue Queue, log *slog.Logger) *Worker {
	return &Worker{engine: engine, queue: queue, log: log}
}

// Start launches the recovery sweep, scheduler and queue consumers until ctx ends.
func (w *Worker) Start(ctx context.Context) {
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

	// Consumers: dispatch queued executions.
	for i := 0; i < 4; i++ {
		go w.consume(ctx)
	}
	w.log.Info("workers started", "consumers", 4)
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

// RequeueQueued re-dispatches every queued execution. The desktop service
// calls this on boot: items buffered in the in-process queue die with the
// process, so resume-on-restart means requeueing what the database still
// holds as queued (the lease claim + node history make this duplicate-safe).
func (w *Worker) RequeueQueued(ctx context.Context) {
	w.requeueRecovered(ctx)
}

// Enqueue pushes an execution id onto the queue.
func (w *Worker) Enqueue(ctx context.Context, execID uuid.UUID) error {
	return w.queue.Enqueue(ctx, execID)
}

// consume delivers executions from the queue until ctx ends.
func (w *Worker) consume(ctx context.Context) {
	w.queue.Consume(ctx, func(ctx context.Context, execID uuid.UUID) {
		w.log.Info("worker picked up execution", "exec", execID)
		final, runErr := w.engine.Run(ctx, execID)
		if runErr != nil {
			w.log.Error("execution failed to run", "exec", execID, "err", runErr)
		} else {
			w.log.Info("execution finished", "exec", execID, "status", final)
		}
	})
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
