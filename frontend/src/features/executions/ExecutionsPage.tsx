import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  CircleCheck, CircleX, LoaderCircle, MinusCircle, Clock, Ban, RotateCw,
  Terminal, Download, CircleDashed, UserCheck,
} from 'lucide-react'
import { useUi } from '../../stores/ui'
import { useExecutions, useExecutionDetail, usePlaybooks } from '../../api/hooks'
import { cancelExecution, retryExecution, fetchExecutionDetail } from '../../api/endpoints'
import { DataTable, type Column } from '../../components/DataTable'
import { Drawer, Tabs, LogConsole, Progress, useNow, ExecBadge, NODE_RUN_COLORS, PageHeader } from '../../components/ui'
import { fmtRel, fmtDur, download, cn } from '../../lib/utils'
import type { ExecutionDTO, NodeRunDTO } from '../../api/endpoints'
import type { ExecStatus, NodeRunStatus } from '../../mock/types'

const NODE_RUN_ICON: Record<string, typeof CircleCheck> = {
  succeeded: CircleCheck, failed: CircleX, running: LoaderCircle, pending: MinusCircle,
  skipped: MinusCircle, timed_out: Clock, cancelled: Ban, waiting_approval: UserCheck,
}

export function ExecutionsPage() {
  const { toast } = useUi()
  const queryClient = useQueryClient()
  const [status, setStatus] = useState('all')
  const [playbookId, setPlaybookId] = useState('')
  const [selectedId, setSelectedId] = useState<string | null>(null)

  const { data, isLoading } = useExecutions({ status, playbookId: playbookId || undefined, limit: 100 }, true)
  const { data: playbooks } = usePlaybooks()
  useNow(15_000)

  const rows = data?.items ?? []
  const anyActive = rows.some((e) => e.status === 'running' || e.status === 'queued')

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['executions'] })
    void queryClient.invalidateQueries({ queryKey: ['execution'] })
  }

  const columns: Column<ExecutionDTO>[] = [
    { key: 'id', header: 'Execution', width: '100px', sort: (a, b) => (a.startedAt ?? '').localeCompare(b.startedAt ?? ''),
      render: (e) => <span className="id-mono" title={e.id}>{e.id.slice(0, 8)}…</span> },
    { key: 'playbookName', header: 'Playbook', sort: (a, b) => a.playbookName.localeCompare(b.playbookName),
      render: (e) => (
        <div className="min-w-0">
          <div className="text-[13px] font-medium truncate max-w-[320px]">{e.playbookName}</div>
          <div className="id-mono text-fg-subtle truncate max-w-[320px]">v{e.version} · {e.trigger}{e.triggerRef ? ` · ${e.triggerRef.slice(0, 8)}…` : ''}</div>
        </div>
      ) },
    { key: 'status', header: 'Status', width: '130px', render: (e) => <ExecBadge status={e.status as ExecStatus} /> },
    { key: 'progress', header: 'Nodes', width: '120px',
      render: (e) => {
        const total = e.nodesTotal ?? 0
        const ok = e.nodesSucceeded ?? 0
        const failed = e.nodesFailed ?? 0
        return (
          <div className="flex items-center gap-2">
            <Progress value={total ? (ok / total) * 100 : 0} className="w-14" color={failed ? 'var(--sev-critical)' : 'var(--accent)'} />
            <span className="tabnum text-[12px] text-fg-muted">{ok}/{total}{failed ? ` · ${failed}✕` : ''}</span>
          </div>
        )
      } },
    { key: 'startedAt', header: 'Started', width: '90px', headerClassName: 'text-right', className: 'text-right',
      sort: (a, b) => (a.startedAt ?? '').localeCompare(b.startedAt ?? ''),
      render: (e) => <span className="text-[12px] text-fg-subtle tabnum">{e.startedAt ? fmtRel(Date.parse(e.startedAt)) : '-'}</span> },
    { key: 'durationMs', header: 'Duration', width: '76px', sort: (a, b) => (a.durationMs ?? 0) - (b.durationMs ?? 0),
      render: (e) => <span className="tabnum text-fg-muted">{e.durationMs ? fmtDur(e.durationMs) : e.status === 'running' ? '…' : '-'}</span> },
    { key: 'actions', header: '', width: '100px',
      render: (e) => (
        <div className="flex gap-1" onClick={(ev) => ev.stopPropagation()}>
          {(e.status === 'running' || e.status === 'queued' || e.status === 'waiting_approval') && (
            <button className="btn btn-xs btn-secondary" title="Cancel execution" aria-label="Cancel execution"
              onClick={async () => { await cancelExecution(e.id); toast(`Cancellation requested for ${e.id.slice(0, 8)}…`, 'info'); invalidate() }}>
              <Ban size={11} />
            </button>
          )}
          {(e.status === 'failed' || e.status === 'cancelled') && (
            <button className="btn btn-xs btn-secondary" title="Retry failed nodes" aria-label="Retry failed nodes"
              onClick={async () => { await retryExecution(e.id); toast(`${e.id.slice(0, 8)}… requeued`); invalidate() }}>
              <RotateCw size={11} />
            </button>
          )}
          <button className="btn btn-xs btn-secondary" title="Export execution JSON" aria-label="Export execution JSON"
            onClick={async () => {
              const detail = await fetchExecutionDetail(e.id)
              download(`${e.id}.json`, JSON.stringify(detail, null, 2))
            }}>
            <Download size={11} />
          </button>
        </div>
      ) },
  ]

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Executions"
        description="Run history from the DAG engine - cancel live runs, retry failed nodes or export the full JSON trace."
      />

      <div className="flex flex-wrap items-center gap-2">
        <select className="input w-44" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Status filter">
          <option value="all">All statuses</option>
          {['completed', 'failed', 'running', 'queued', 'cancelled', 'waiting_approval', 'timed_out'].map((s) => <option key={s} value={s}>{s.replace('_', ' ')}</option>)}
        </select>
        <select className="input w-64" value={playbookId} onChange={(e) => setPlaybookId(e.target.value)} aria-label="Playbook filter">
          <option value="">All playbooks</option>
          {(playbooks?.items ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
        <span className="text-[12px] text-fg-subtle">
          {isLoading ? 'loading…' : `${data?.total ?? 0} executions · live DAG engine`}
          {anyActive && <span className="ml-2" style={{ color: 'var(--sev-info-fg)' }}>● polling every 2.5s</span>}
        </span>
      </div>

      <div className="card">
        <DataTable columns={columns} rows={rows} initialSortKey="startedAt" initialSortDir="desc"
          onRowClick={(e) => setSelectedId(e.id)} dense />
      </div>

      {selectedId && (
        <Drawer open onClose={() => setSelectedId(null)} width={640}
          title="Execution detail"
          subtitle={<span className="id-mono" title={selectedId}>{selectedId.slice(0, 8)}… · live from the DAG engine</span>}>
          <ExecDetail execId={selectedId} />
        </Drawer>
      )}
    </div>
  )
}

function ExecStatusBadge({ status }: { status: string }) {
  const styles: Record<string, string> = {
    completed: 'bg-[color:var(--sev-success-bg)] text-[color:var(--sev-success-fg)] border-[color:var(--sev-success-border)]',
    succeeded: 'bg-[color:var(--sev-success-bg)] text-[color:var(--sev-success-fg)] border-[color:var(--sev-success-border)]',
    failed: 'bg-[color:var(--sev-critical-bg)] text-[color:var(--sev-critical-fg)] border-[color:var(--sev-critical-border)]',
    running: 'bg-[color:var(--sev-info-bg)] text-[color:var(--sev-info-fg)] border-[color:var(--sev-info-border)]',
    queued: 'border-border bg-panel-2 text-fg-muted',
    pending: 'border-border bg-panel-2 text-fg-muted',
    skipped: 'border-border bg-panel-2 text-fg-subtle',
    cancelled: 'border-border bg-panel-2 text-fg-subtle',
    timed_out: 'bg-[color:var(--sev-pending-bg)] text-[color:var(--sev-pending-fg)] border-[color:var(--sev-pending-border)]',
    waiting_approval: 'bg-[color:var(--sev-warning-bg)] text-[color:var(--sev-warning-fg)] border-[color:var(--sev-warning-border)]',
  }
  return <span className={cn('chip border', styles[status] ?? styles.queued)}>{status.replace('_', ' ')}</span>
}

function ExecDetail({ execId }: { execId: string }) {
  const { toast } = useUi()
  const queryClient = useQueryClient()
  const { data: exec } = useExecutionDetail(execId, true)
  const [tab, setTab] = useState<'nodes' | 'logs'>('nodes')
  const [openNode, setOpenNode] = useState<string | null>(null)

  const retryMut = useMutation({
    mutationFn: () => retryExecution(execId),
    onSuccess: () => { toast(`${execId.slice(0, 8)}… requeued - failed nodes will re-run at attempt+1`); void queryClient.invalidateQueries({ queryKey: ['execution', execId] }) },
  })

  const nodes = exec?.nodeRuns ?? []
  const poll = exec?.status === 'running' || exec?.status === 'queued'
  const succeeded = nodes.filter((n) => n.status === 'succeeded').length
  const failed = nodes.filter((n) => n.status === 'failed' || n.status === 'timed_out').length
  const retries = nodes.reduce((s, n) => s + (n.attempt - 1), 0)

  return (
    <div>
      <div className="px-4 py-3 border-b border-border grid grid-cols-4 gap-2">
        <MiniStat label="Status" value={<ExecStatusBadge status={exec?.status ?? '…'} />} />
        <MiniStat label="Nodes" value={`${succeeded}/${nodes.length}`} sub={failed ? `${failed} failed` : undefined} />
        <MiniStat label="Duration" value={exec?.durationMs ? fmtDur(exec.durationMs) : poll ? 'running…' : '-'} />
        <MiniStat label="Retries" value={String(retries)} />
      </div>

      <div className="px-4 py-2 border-b border-border flex gap-1.5">
        {poll && <span className="chip bg-[color:var(--sev-info-bg)] text-[color:var(--sev-info-fg)] border-[color:var(--sev-info-border)]">live · polling</span>}
        {poll && exec && (
          <button className="btn btn-xs btn-danger" onClick={async () => { await cancelExecution(exec.id); toast('Cancellation requested', 'info') }}>
            <Ban size={11} /> Cancel
          </button>
        )}
        {failed > 0 && (
          <button className="btn btn-xs btn-secondary" disabled={retryMut.isPending} onClick={() => retryMut.mutate()}>
            <RotateCw size={11} /> Retry failed nodes
          </button>
        )}
      </div>

      <div className="px-4 pt-2">
        <Tabs active={tab} onChange={(t) => setTab(t as 'nodes' | 'logs')} tabs={[
          { id: 'nodes', label: 'Node executions', count: nodes.length },
          { id: 'logs', label: 'Consolidated log' },
        ]} />
      </div>

      <div className="p-4">
        {tab === 'nodes' ? (
          <div className="space-y-1.5">
            {nodes.map((n, i) => (
              <NodeRow key={n.id} n={n} idx={i} open={openNode === n.nodeKey}
                onToggle={() => setOpenNode((o) => (o === n.nodeKey ? null : n.nodeKey))} />
            ))}
          </div>
        ) : (
          <LogConsole lines={nodes.flatMap((n) => (n.logs ?? []).map((l) => `[${l.ts.slice(11, 19)}] [${n.label}] ${l.msg}`))} />
        )}
      </div>
    </div>
  )
}

function MiniStat({ label, value, sub }: { label: string; value: React.ReactNode; sub?: string }) {
  return (
    <div className="rounded-md bg-panel-2 border border-border/60 px-2.5 py-1.5">
      <div className="text-[10px] uppercase tracking-wide text-fg-subtle">{label}</div>
      <div className="text-[13px] font-semibold mt-0.5 flex items-center gap-1.5 flex-wrap tabnum">{value}</div>
      {sub && <div className="text-[10px] text-[color:var(--sev-critical-fg)]">{sub}</div>}
    </div>
  )
}

function NodeRow({ n, idx, open, onToggle }: { n: NodeRunDTO; idx: number; open: boolean; onToggle: () => void }) {
  const Icon = NODE_RUN_ICON[n.status] ?? CircleDashed
  const color = NODE_RUN_COLORS[n.status as NodeRunStatus] ?? 'text-fg-subtle'
  const failed = n.status === 'failed' || n.status === 'timed_out'
  return (
    <div className={cn('card', failed && 'border-[color:color-mix(in_srgb,var(--sev-critical)_45%,var(--border))]')}>
      <button className="w-full flex items-center gap-2.5 px-3 py-2 text-left cursor-pointer" onClick={onToggle}>
        <span className="tabnum text-[10px] text-fg-subtle w-4">{String(idx + 1).padStart(2, '0')}</span>
        <span className={cn('shrink-0', color, n.status === 'running' && 'animate-spin')}><Icon size={14} /></span>
        <span className="min-w-0 flex-1">
          <span className="block text-[12.5px] font-medium truncate">{n.label}</span>
          <span className="block id-mono text-fg-subtle truncate">
            {n.nodeType} · <span title={n.nodeKey}>{n.nodeKey}</span> · attempt {n.attempt} · {n.durationMs ? fmtDur(n.durationMs) : '-'}
            {n.startedAt ? ` · ${fmtRel(Date.parse(n.startedAt))}` : ''}
          </span>
        </span>
        <ExecStatusBadge status={n.status} />
      </button>
      {open && (
        <div className="border-t border-border px-3 py-2.5">
          {n.error && (
            <div className="mb-2 rounded-md border border-[color:var(--sev-critical-border)] bg-[color:var(--sev-critical-bg)] px-2.5 py-1.5 text-[12px] text-[color:var(--sev-critical-fg)] flex items-start gap-1.5">
              <CircleX size={13} className="mt-0.5 shrink-0" />
              <div>
                <div className="font-medium">Node failure (attempt {n.attempt})</div>
                <div className="text-[11.5px] mt-0.5">{n.error}</div>
              </div>
            </div>
          )}
          <div className="text-[10px] uppercase tracking-wide text-fg-subtle mb-1 flex items-center gap-1">
            <Terminal size={10} /> node log - secrets redacted
          </div>
          <LogConsole lines={(n.logs ?? []).map((l) => `[${l.ts.slice(11, 19)}] ${l.msg}`)} />
        </div>
      )}
    </div>
  )
}
