// Executor: walks the compiled DAG, persists per-node state, enforces
// timeouts and retry policies, supports cancellation, and recovers after a
// crash via DB leases (completed nodes are never re-run).
package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand"
	"time"

	"github.com/google/uuid"

	"soar/backend/audit"
	"soar/backend/nodes"
)

func (e *Engine) enqueue(ctx context.Context, execID uuid.UUID) error {
	if e.enqueuer != nil {
		return e.enqueuer(ctx, execID)
	}
	return nil
}

const (
	defaultNodeTimeout = 30 * time.Second
	leaseTTL           = 45 * time.Second
	leaseHeartbeat     = 10 * time.Second
	maxNodeAttempts    = 5
	maxLogsPerNode     = 200
)

type Engine struct {
	store       Store
	registry    *nodes.Registry
	log         *slog.Logger
	audit       audit.ChainStore
	concurrency int // parallel nodes per execution
	enqueuer    func(ctx context.Context, execID uuid.UUID) error
}

func NewEngine(store Store, reg *nodes.Registry, aud audit.ChainStore, log *slog.Logger, concurrency int) *Engine {
	if concurrency <= 0 || concurrency > 32 {
		concurrency = 6
	}
	return &Engine{store: store, registry: reg, audit: aud, log: log, concurrency: concurrency}
}

// SetEnqueuer lets the worker layer re-enqueue resumed executions.
func (e *Engine) SetEnqueuer(fn func(ctx context.Context, execID uuid.UUID) error) {
	e.enqueuer = fn
}

// ---- state ----

type nodeState struct {
	status  string // pending|running|succeeded|failed|skipped|cancelled
	output  map[string]any
	branch  string // for conditions: chosen branch
	attempt int
}

type runState struct {
	exec              ExecRow
	graph             *CompiledGraph
	status            map[string]*nodeState
	vars              map[string]any
	alert             map[string]any
	input             map[string]any
	execPlaybookName  string
	cancel            context.CancelFunc
	parent            context.Context
}

type ExecRow struct {
	ID           uuid.UUID
	PlaybookID   uuid.UUID
	VersionID    uuid.UUID
	Status       string
	Trigger      string
	TriggerRef   *string
	AlertID      *uuid.UUID
	Input        json.RawMessage
	Vars         json.RawMessage
	StartedAt    *time.Time
}

// Run executes a queued execution to a terminal state. ctx governs the
// worker's lifetime (shutdown); per-node timeouts are layered on top.
func (e *Engine) Run(ctx context.Context, execID uuid.UUID) (finalStatus string, err error) {
	// Load execution + claim lease.
	exec, graph, claimed, err := e.loadAndClaim(ctx, execID)
	if err != nil {
		return "", err
	}
	if !claimed {
		return "", fmt.Errorf("execution not found")
	}

	rs := &runState{
		exec:   *exec,
		graph:  graph,
		status: map[string]*nodeState{},
		vars:   map[string]any{},
		input:  map[string]any{},
	}
	_ = json.Unmarshal(exec.Vars, &rs.vars)
	_ = json.Unmarshal(exec.Input, &rs.input)

	// Playbook display name for approval records.
	if pbName, err := e.playbookName(ctx, exec.PlaybookID); err == nil {
		rs.execPlaybookName = pbName
	}

	if exec.AlertID != nil {
		if alert, err := e.fetchAlertMap(ctx, *exec.AlertID); err == nil {
			rs.alert = alert
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	rs.cancel = cancel
	defer cancel()

	// Heartbeat: keep the lease alive while we run.
	hbStop := make(chan struct{})
	go func() {
		t := time.NewTicker(leaseHeartbeat)
		defer t.Stop()
		for {
			select {
			case <-hbStop:
				return
			case <-t.C:
				_ = e.store.HeartbeatLease(context.Background(), execID, leaseTTL.Seconds())
			}
		}
	}()
	defer close(hbStop)

	e.markNodesFromHistory(ctx, execID, rs) // resume support: skip completed nodes

	status := e.loop(runCtx, rs)

	ended := time.Now().UTC()
	finalErr := e.finalizeExecution(ctx, execID, status, rs, ended)
	if finalErr != nil {
		e.log.Error("finalize execution", "err", finalErr, "exec", execID)
	}
	return status, nil
}

// loadAndClaim fetches the execution and graph, transitioning queued → running.
// claimed is false when the execution does not exist or is not claimable.
func (e *Engine) loadAndClaim(ctx context.Context, execID uuid.UUID) (*ExecRow, *CompiledGraph, bool, error) {
	exec, compiledRaw, claimed, err := e.store.LoadAndClaim(ctx, execID, "worker", int(leaseTTL.Seconds()))
	if err != nil || !claimed {
		return nil, nil, claimed, err
	}
	var graph CompiledGraph
	if err := json.Unmarshal(compiledRaw, &graph); err != nil {
		return nil, nil, true, fmt.Errorf("corrupt compiled graph: %w", err)
	}
	return exec, &graph, true, nil
}

// markNodesFromHistory restores node states from prior attempts (crash recovery):
// succeeded nodes are never re-run; interrupted nodes resume at maxAttempt+1.
func (e *Engine) markNodesFromHistory(ctx context.Context, execID uuid.UUID, rs *runState) {
	maxAttempts, err := e.store.MaxNodeAttempts(ctx, execID)
	if err != nil {
		return
	}

	history, err := e.store.LatestNodeStatuses(ctx, execID)
	if err != nil {
		return
	}
	for _, r := range history {
		if r.Status != "succeeded" && r.Status != "skipped" {
			continue // interrupted/failed — will re-run at maxAttempt+1
		}
		st := &nodeState{status: r.Status, attempt: maxAttempts[r.Key]}
		if len(r.Output) > 0 {
			_ = json.Unmarshal(r.Output, &st.output)
		}
		rs.status[r.Key] = st
	}
	// Non-terminal nodes start from their max attempt so re-runs get fresh rows.
	for key, ma := range maxAttempts {
		if _, exists := rs.status[key]; !exists {
			rs.status[key] = &nodeState{status: "pending", attempt: ma}
		}
	}
}

// loop is the scheduler event loop.
func (e *Engine) loop(ctx context.Context, rs *runState) string {
	type completion struct {
		key    string
		status string
		output map[string]any
		branch string
		err    error
	}

	for k := range rs.graph.keySet() {
		if _, ok := rs.status[k]; !ok {
			rs.status[k] = &nodeState{status: "pending", attempt: 0}
		}
	}

	completions := make(chan completion)
	running := 0

	dispatch := func() bool {
		dispatched := false
		for _, key := range rs.graph.Order {
			st := rs.status[key]
			if st.status != "pending" || running >= e.concurrency {
				continue
			}
			if !e.nodeReady(rs, key) {
				continue
			}
			// Skip propagation: all incoming sources terminal but none active-succeeded.
			if e.allParentsDead(rs, key) {
				st.status = "skipped"
				e.persistNodeSkipped(context.Background(), rs, key)
				dispatched = true
				continue
			}
			st.status = "running"
			st.attempt++
			running++
			go func(key string, attempt int) {
				st, out, branch, nerr := e.runNode(ctx, rs, key, attempt)
				completions <- completion{key: key, status: st, output: out, branch: branch, err: nerr}
			}(key, st.attempt)
			dispatched = true
		}
		return dispatched
	}

	dispatch()

	for running > 0 {
		var res completion
		select {
		case <-ctx.Done():
			// Worker shutting down: persist running state; lease expiry requeues.
			e.log.Info("worker shutdown — execution will be recovered via lease", "exec", rs.exec.ID)
			return "running"
		case res = <-completions:
		}

		running--
		st := rs.status[res.key]
		switch res.status {
		case "succeeded":
			st.status = "succeeded"
			st.output = res.output
			st.branch = res.branch
		case "failed":
			st.status = "failed"
		case "cancelled":
			st.status = "cancelled"
		case "waiting_approval":
			// Execution parked: approval request created, node row persisted.
			st.status = "waiting_approval"
			e.log.Info("execution waiting for approval", "exec", rs.exec.ID, "node", res.key)
			return "waiting_approval"
		}

		// Cancellation check between nodes.
		var execStatus string
		if s, err := e.store.GetExecutionStatus(context.Background(), rs.exec.ID); err == nil {
			execStatus = s
		}
		if execStatus == "cancelled" {
			e.log.Info("cancellation observed", "exec", rs.exec.ID)
			e.persistNodeStatuses(context.Background(), rs)
			return "cancelled"
		}

		// Condition branch gating: deactivate non-chosen outgoing edges.
		if st.branch != "" {
			for _, edge := range rs.graph.Edges {
				if edge.Source == res.key && edge.Branch != "" && edge.Branch != st.branch {
					// The dead-branch target is skipped unless it has another live path.
					if tgt := rs.status[edge.Target]; tgt != nil && tgt.status == "pending" {
						if !e.hasActiveIncoming(rs, edge.Target, edge.Source, edge.Branch) {
							tgt.status = "skipped"
							e.persistNodeSkipped(context.Background(), rs, edge.Target)
						}
					}
				}
			}
		}

		e.persistNodeCompletion(context.Background(), rs, res.key, res.output, res.err)
		dispatch()
	}

	// Everything terminal — decide final status.
	failed, anyRan := false, false
	for _, st := range rs.status {
		switch st.status {
		case "failed":
			failed = true
		case "succeeded", "skipped":
			anyRan = true
		}
	}
	switch {
	case failed:
		return "failed"
	case anyRan:
		return "completed"
	default:
		return "failed"
	}
}

// nodeReady: every incoming edge's source is succeeded AND branch matches.
func (e *Engine) nodeReady(rs *runState, key string) bool {
	parents := rs.graph.incoming(key)
	if len(parents) == 0 {
		return true // roots (triggers)
	}
	for _, edge := range parents {
		st := rs.status[edge.Source]
		if st == nil || st.status != "succeeded" {
			return false
		}
		if edge.Branch != "" && edge.Branch != st.branch {
			return false
		}
	}
	return true
}

// allParentsDead: every incoming source is terminal and none succeeded.
func (e *Engine) allParentsDead(rs *runState, key string) bool {
	parents := rs.graph.incoming(key)
	if len(parents) == 0 {
		return false
	}
	for _, edge := range parents {
		st := rs.status[edge.Source]
		if st == nil {
			return false
		}
		switch st.status {
		case "succeeded":
			if edge.Branch == "" || edge.Branch == st.branch {
				return false // a live path exists
			}
		case "pending", "running":
			return false // still in play
		}
	}
	return true
}

func (e *Engine) hasActiveIncoming(rs *runState, key, deadSource, deadBranch string) bool {
	for _, edge := range rs.graph.incoming(key) {
		if edge.Source == deadSource && edge.Branch == deadBranch {
			continue
		}
		st := rs.status[edge.Source]
		if st == nil {
			return true
		}
		if st.status == "succeeded" && (edge.Branch == "" || edge.Branch == st.branch) {
			return true
		}
		if st.status == "pending" || st.status == "running" {
			return true
		}
	}
	return false
}

// runNode executes one node attempt with timeout + retry.
func (e *Engine) runNode(ctx context.Context, rs *runState, key string, attempt int) (status string, output map[string]any, branch string, err error) {
	cn := rs.graph.nodeByKey(key)
	def := e.registry.Get(cn.Type)
	if def == nil {
		return "failed", nil, "", fmt.Errorf("unknown node type %q at runtime", cn.Type)
	}

	// Approval gates pause the execution instead of executing.
	if def.Category == nodes.CategoryApproval {
		st, perr := e.PauseForApproval(ctx, rs, key, attempt)
		return st, nil, "", perr
	}
	instance, err := e.registry.New(cn.Type)
	if err != nil {
		return "failed", nil, "", err
	}

	// Timeout + retry policy from config.
	timeout := defaultNodeTimeout
	retryMax := 1
	backoff := 400 * time.Millisecond
	var cfg map[string]any
	_ = json.Unmarshal(cn.Config, &cfg)
	if v, ok := cfg["timeoutMs"].(float64); ok && v > 0 && v <= 300_000 {
		timeout = time.Duration(v) * time.Millisecond
	}
	if retry, ok := cfg["retry"].(map[string]any); ok {
		if a, ok := retry["attempts"].(float64); ok && a >= 1 && a <= maxNodeAttempts {
			retryMax = int(a)
		}
		if b, ok := retry["backoffMs"].(float64); ok && b >= 0 {
			backoff = time.Duration(b) * time.Millisecond
		}
	}

	// Persist attempt rows (running) — idempotency key: (execution, node, attempt).
	inputs := e.collectInputs(rs, key)
	logs := &nodes.Logger{}

	var out map[string]any
	execErr := error(nil)
	for attemptNum := attempt; attemptNum < attempt+retryMax; attemptNum++ {
		nodeCtx, cancel := context.WithTimeout(ctx, timeout)
		ec := &nodes.ExecContext{
			Context:     nodeCtx,
			ExecutionID: rs.exec.ID,
			RunKey:      key,
			Attempt:     attemptNum,
			Config:      e.templatedConfig(cn.Config, rs),
			Inputs:      inputs,
			Alert:       rs.alert,
			Vars:        rs.vars,
			Logger:      logs,
			Deps:        e.registryDeps(),
		}
		_ = e.store.UpsertNodeRunning(context.Background(), rs.exec.ID, key, cn.Type, cn.Label, attemptNum, marshalOrEmpty(inputs), marshalLogs(logs.Lines()))

		started := time.Now()
		out, execErr = safeExecute(instance, ec)
		dur := time.Since(started)
		cancel()

		if execErr == nil {
			e.log.Debug("node succeeded", "exec", rs.exec.ID, "node", key, "dur_ms", dur.Milliseconds())
			break
		}
		if ctx.Err() != nil {
			// Worker shutting down or execution cancelled — do not retry.
			return "cancelled", nil, "", execErr
		}
		if attemptNum < attempt+retryMax-1 {
			sleep := backoff * time.Duration(1<<(attemptNum-attempt))
			sleep += time.Duration(rand.Int63n(int64(backoff/2) + 1))
			logs.Warn("attempt %d failed (%v) — retrying in %v (exponential backoff + jitter)", attemptNum, execErr, sleep)
			select {
			case <-time.After(sleep):
			case <-ctx.Done():
				return "cancelled", nil, "", ctx.Err()
			}
		}
	}

	// Persist final logs on the last attempt row.
	if len(logs.Lines()) > maxLogsPerNode {
		logs.Trim(maxLogsPerNode)
	}
	lastAttempt := attempt
	if execErr != nil && retryMax > 1 {
		lastAttempt = attempt + retryMax - 1
	}
	_ = e.store.UpdateNodeLogs(context.Background(), rs.exec.ID, key, lastAttempt, marshalLogs(logs.Lines()))

	if execErr != nil {
		return "failed", nil, "", execErr
	}
	branchOut := ""
	if out != nil {
		if b, ok := out["branch"].(string); ok {
			branchOut = b
		}
	}
	return "succeeded", out, branchOut, nil
}

func (e *Engine) registryDeps() *nodes.Deps { return e.registry.Deps() }

// safeExecute isolates node panics.
func safeExecute(n nodes.Node, ec *nodes.ExecContext) (out map[string]any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("node panicked: %v", r)
		}
	}()
	return n.Execute(ec)
}

// collectInputs: outputs of every succeeded node in the run, keyed by node
// key. Expression references (`{{ nodes.<key>.output }}`) resolve against
// the whole run, not just direct parents.
func (e *Engine) collectInputs(rs *runState, key string) map[string]any {
	out := map[string]any{}
	for id, st := range rs.status {
		if st.status == "succeeded" && st.output != nil {
			out[id] = st.output
		}
	}
	return out
}

// templatedConfig renders {{ expressions }} in string config values.
func (e *Engine) templatedConfig(raw json.RawMessage, rs *runState) map[string]any {
	var cfg map[string]any
	_ = json.Unmarshal(raw, &cfg)
	ctx := map[string]any{
		"alert":     rs.alert,
		"vars":      rs.vars,
		"execution": map[string]any{"id": rs.exec.ID.String()},
	}
	nodesOut := map[string]any{}
	for k, st := range rs.status {
		if st.status == "succeeded" && st.output != nil {
			nodesOut[k] = map[string]any{"output": st.output}
		}
	}
	ctx["nodes"] = nodesOut
	if rendered, ok := nodes.RenderConfig(cfg, ctx).(map[string]any); ok {
		return rendered
	}
	return cfg
}
