import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AreaChart, Area, XAxis, YAxis, CartesianGrid, Tooltip, ResponsiveContainer,
} from 'recharts'
import { ArrowRight, RefreshCw, Circle, Clock, UserCheck } from 'lucide-react'
import {
  fetchAlerts, fetchIncidents, fetchExecutions, fetchApprovals, fetchIntegrations,
} from '../../api/endpoints'
import type { ApprovalRow, ExecutionDTO } from '../../api/endpoints'
import type { Severity } from '../../mock/types'
import {
  KpiCard, CardTitle, PageHeader, SevBadge, SEV_BAR_COLORS, ExecBadge, IncidentBadge, Dot, Avatar, Progress,
  EmptyState, Skeleton, toneFg, toneBg,
} from '../../components/ui'
import { DataTable, type Column } from '../../components/DataTable'
import type { IncidentListItem } from '../../api/types'
import { fmtRel, fmtCountdown, fmtDur, fmtTime, cn } from '../../lib/utils'

const RANGES = [
  { id: '24h', label: '24h', ms: 86_400_000 },
  { id: '7d', label: '7d', ms: 7 * 86_400_000 },
  { id: '30d', label: '30d', ms: 30 * 86_400_000 },
] as const
type RangeId = (typeof RANGES)[number]['id']

const CHART_GRID = 'var(--border)'
const CHART_TICK = { fill: 'var(--fg-subtle)', fontSize: 10 }

function chartTooltipStyle(): React.CSSProperties {
  return {
    background: 'var(--panel)', border: '1px solid var(--border)', borderRadius: 10,
    fontSize: 12, boxShadow: 'var(--shadow-pop)', padding: '8px 12px',
  }
}

export function OverviewPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [range, setRange] = useState<RangeId>('24h')
  const rangeMs = RANGES.find((r) => r.id === range)!.ms
  const cutoff = Date.now() - rangeMs

  // ---- live data -------------------------------------------------------------
  const incidentsAll = useQuery({
    queryKey: ['overview', 'incidents-recent'], queryFn: () => fetchIncidents({ limit: 8 }),
    refetchInterval: 30_000,
  })
  const incidentsOpen = useQuery({
    queryKey: ['overview', 'incidents-open'], queryFn: () => fetchIncidents({ status: 'open', limit: 1 }),
    refetchInterval: 30_000,
  })
  const alerts = useQuery({
    queryKey: ['overview', 'alerts'], queryFn: () => fetchAlerts({ limit: 200 }),
    refetchInterval: 30_000,
  })
  const executions = useQuery({
    queryKey: ['overview', 'executions'], queryFn: () => fetchExecutions({ limit: 200 }),
    refetchInterval: 15_000,
  })
  const approvals = useQuery({
    queryKey: ['approvals', 'pending'], queryFn: () => fetchApprovals('pending'),
    refetchInterval: 30_000,
  })
  const integrations = useQuery({
    queryKey: ['overview', 'integrations'], queryFn: fetchIntegrations,
    refetchInterval: 60_000,
  })

  const lastSync = Math.max(
    incidentsAll.dataUpdatedAt, alerts.dataUpdatedAt, executions.dataUpdatedAt,
    approvals.dataUpdatedAt, integrations.dataUpdatedAt, 0,
  )
  const live = ![incidentsAll, alerts, executions, approvals, integrations].some((q) => q.isError)

  function refreshAll() {
    queryClient.invalidateQueries({ queryKey: ['overview'] })
    queryClient.invalidateQueries({ queryKey: ['approvals'] })
  }

  // ---- derived ----------------------------------------------------------------
  const windowAlerts = useMemo(
    () => (alerts.data?.items ?? []).filter((a) => a.receivedAt >= cutoff),
    [alerts.data, cutoff],
  )
  const windowExecs = useMemo(
    () => (executions.data?.items ?? []).filter((e) => e.startedAt && Date.parse(e.startedAt) >= cutoff),
    [executions.data, cutoff],
  )
  const completed = windowExecs.filter((e) => e.status === 'completed')
  const successRate = windowExecs.length ? (completed.length / windowExecs.length) * 100 : 0
  const active = useMemo(
    () => (executions.data?.items ?? []).filter((e) => ['running', 'queued', 'waiting_approval'].includes(e.status)),
    [executions.data],
  )
  const openTotal = incidentsOpen.data?.total ?? 0
  const openCritical = (incidentsAll.data?.items ?? []).filter((i) => i.severity === 'critical' && i.status !== 'closed').length
  const unassigned = windowAlerts.filter((a) => a.status === 'new').length
  const hoursSaved = Math.round(completed.length * 0.31 * 10) / 10

  const sevCounts = (['critical', 'high', 'medium', 'low', 'info'] as const).map((s) => ({
    sev: s, count: windowAlerts.filter((a) => a.severity === s).length,
  }))
  const maxSev = Math.max(...sevCounts.map((s) => s.count), 1)

  // Execution trend, bucketed per day (or per hour within 24h).
  const trend = useMemo(() => {
    const src = executions.data?.items ?? []
    const buckets = new Map<string, { label: string; completed: number; failed: number; gated: number }>()
    const keyOf = (iso: string) => {
      const d = new Date(iso)
      if (range === '24h') {
        const h = new Date(d)
        h.setMinutes(0, 0, 0)
        return { key: String(h.getTime()), label: fmtTime(h.getTime()).slice(0, 5) }
      }
      const day = new Date(d)
      day.setHours(0, 0, 0, 0)
      return { key: String(day.getTime()), label: day.toLocaleDateString(undefined, range === '7d' ? { weekday: 'short' } : { month: 'short', day: 'numeric' }) }
    }
    for (const e of src) {
      if (!e.startedAt || Date.parse(e.startedAt) < cutoff) continue
      const { key, label } = keyOf(e.startedAt)
      const b = buckets.get(key) ?? { label, completed: 0, failed: 0, gated: 0 }
      if (e.status === 'completed') b.completed += 1
      else if (e.status === 'failed' || e.status === 'timed_out' || e.status === 'cancelled') b.failed += 1
      else if (e.status === 'waiting_approval') b.gated += 1
      buckets.set(key, b)
    }
    return [...buckets.entries()]
      .sort(([a], [b]) => Number(a) - Number(b))
      .map(([, v]) => v)
  }, [executions.data, cutoff, range])

  const pendingApprovals = useMemo(() => {
    const items = approvals.data?.items ?? []
    return [...items].sort((a, b) => {
      const sevRank = (s: string) => (s === 'critical' ? 0 : s === 'high' ? 1 : s === 'medium' ? 2 : 3)
      const dl = (r: ApprovalRow) => Date.parse(r.expiresAt)
      return sevRank(a.severity) - sevRank(b.severity) || dl(a) - dl(b)
    })
  }, [approvals.data])

  const integrationRows = useMemo(() => {
    const rows = integrations.data?.items ?? []
    const rank = (s: string) => (s === 'degraded' ? 0 : s === 'disconnected' || s === 'error' ? 1 : s === 'healthy' ? 2 : 3)
    return [...rows].sort((a, b) => rank(a.healthStatus) - rank(b.healthStatus))
  }, [integrations.data])

  const loading = executions.isLoading && alerts.isLoading

  // ---- incident table columns ---------------------------------------------------
  const incidentCols: Column<IncidentListItem>[] = [
    { key: 'ref', header: 'ID', className: 'id-mono text-fg-muted w-[110px]', render: (i) => i.ref },
    { key: 'severity', header: 'Severity', width: '100px', render: (i) => <SevBadge sev={i.severity} size="sm" />, sort: (a, b) => rank(a.severity) - rank(b.severity) },
    { key: 'title', header: 'Title', render: (i) => <span className="font-medium">{i.title}</span> },
    { key: 'assignee', header: 'Assignee', width: '170px', render: (i) => (
      <span className="flex items-center gap-2"><Avatar name={i.assignee} size={22} /><span className="text-[12.5px] text-fg-muted truncate">{i.assignee === 'unassigned' ? '-' : i.assignee}</span></span>
    ) },
    { key: 'openTasks', header: 'Open tasks', width: '100px', className: 'text-center', render: (i) => <span className="text-[12.5px]">{i.openTasks}</span> },
    { key: 'status', header: 'Status', width: '120px', render: (i) => <IncidentBadge status={i.status} /> },
    { key: 'updatedAt', header: 'Updated', width: '110px', className: 'text-right', render: (i) => <span className="text-[12px] text-fg-subtle">{fmtRel(i.updatedAt)}</span>, sort: (a, b) => a.updatedAt - b.updatedAt },
  ]

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Overview"
        description="Live security-operations posture across alerts, incidents, and automation."
        meta={
          <div className="flex items-center gap-3 text-[12px] text-fg-subtle">
            <span className="inline-flex items-center gap-1.5" title={live ? 'Connected to the SOAR API' : 'API connection issue'}>
              <Circle size={7} fill={live ? 'var(--sev-success)' : 'var(--sev-critical)'} strokeWidth={0} />
              {live ? 'Live' : 'Degraded'}
            </span>
            {lastSync > 0 && <span>Synced {fmtRel(lastSync)}</span>}
          </div>
        }
      >
        <div className="segmented" role="group" aria-label="Time range">
          {RANGES.map((r) => (
            <button key={r.id} onClick={() => setRange(r.id)} aria-pressed={range === r.id}
              className="segmented-item">
              {r.label}
            </button>
          ))}
        </div>
        <button className="btn btn-secondary btn-icon" onClick={refreshAll} aria-label="Refresh data">
          <RefreshCw size={14} className={cn(loading && 'animate-spin')} />
        </button>
      </PageHeader>

      {/* ---- Row 1: KPIs ---- */}
      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <KpiCard label="Open incidents" value={incidentsOpen.isLoading ? '-' : openTotal}
          sub={openCritical > 0 ? `${openCritical} critical severity` : 'no critical incidents'}
          status={openCritical > 0 ? { tone: 'critical', label: 'attention' } : { tone: 'success', label: 'stable' }}
          onClick={() => navigate('/incidents')} />
        <KpiCard label={`Alerts · ${RANGES.find((r) => r.id === range)!.label}`} value={loading ? '-' : windowAlerts.length}
          sub={`${unassigned} unassigned`} onClick={() => navigate('/alerts')} />
        <KpiCard label="Playbook executions" value={loading ? '-' : windowExecs.length}
          sub={`${active.length} active now`}
          trend={windowExecs.length ? { dir: successRate >= 90 ? 'up' : 'down', text: `${successRate.toFixed(0)}% success`, tone: successRate >= 90 ? 'success' : 'critical' } : undefined}
          onClick={() => navigate('/executions')} />
        <KpiCard label="Analyst hours saved" value={loading ? '-' : `${hoursSaved}h`}
          sub="0.31h avg per completed run" onClick={() => navigate('/analytics')} />
      </div>

      {/* ---- Row 2: activity (65/35) ---- */}
      <div className="grid grid-cols-1 xl:grid-cols-[1.9fr_1fr] gap-4">
        <div className="card p-5 min-w-0">
          <CardTitle
            title="Playbook execution trend"
            sub={`Completed vs failed vs approval-gated · last ${RANGES.find((r) => r.id === range)!.label}`}
            right={
              <div className="flex gap-3 text-[11.5px] text-fg-muted">
                <span className="flex items-center gap-1.5"><Dot color="var(--accent)" /> completed</span>
                <span className="flex items-center gap-1.5"><Dot color="var(--sev-critical)" /> failed</span>
                <span className="flex items-center gap-1.5"><Dot color="var(--sev-warning)" /> gated</span>
              </div>
            }
          />
          {loading ? (
            <Skeleton style={{ height: 220 }} className="w-full" />
          ) : trend.length === 0 ? (
            <EmptyState title="No executions in this period" body="Run a playbook from the Alert Inbox or Playbooks page to see activity here." />
          ) : (
            <div style={{ width: '100%', height: 220 }}>
              <ResponsiveContainer>
                <AreaChart data={trend} margin={{ top: 4, right: 8, left: -18, bottom: 0 }}>
                  <defs>
                    <linearGradient id="ovCompleted" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="var(--accent)" stopOpacity={0.22} />
                      <stop offset="100%" stopColor="var(--accent)" stopOpacity={0.02} />
                    </linearGradient>
                    <linearGradient id="ovFailed" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="var(--sev-critical)" stopOpacity={0.16} />
                      <stop offset="100%" stopColor="var(--sev-critical)" stopOpacity={0.02} />
                    </linearGradient>
                    <linearGradient id="ovGated" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="var(--sev-warning)" stopOpacity={0.16} />
                      <stop offset="100%" stopColor="var(--sev-warning)" stopOpacity={0.02} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid stroke={CHART_GRID} strokeDasharray="3 3" vertical={false} />
                  <XAxis dataKey="label" tick={CHART_TICK} axisLine={false} tickLine={false}
                    interval={range === '30d' ? 4 : range === '7d' ? 0 : 3} minTickGap={24} />
                  <YAxis tick={CHART_TICK} axisLine={false} tickLine={false} allowDecimals={false} width={40} />
                  <Tooltip contentStyle={chartTooltipStyle()} labelStyle={{ color: 'var(--fg-muted)', marginBottom: 4 }}
                    cursor={{ stroke: CHART_GRID }} />
                  <Area type="linear" dataKey="completed" stackId="1" stroke="var(--accent)" fill="url(#ovCompleted)" strokeWidth={1.5} name="Completed" />
                  <Area type="linear" dataKey="failed" stackId="1" stroke="var(--sev-critical)" fill="url(#ovFailed)" strokeWidth={1.5} name="Failed" />
                  <Area type="linear" dataKey="gated" stackId="1" stroke="var(--sev-warning)" fill="url(#ovGated)" strokeWidth={1.5} name="Approval-gated" />
                </AreaChart>
              </ResponsiveContainer>
            </div>
          )}
        </div>

        {/* Pending approvals */}
        <div className="card p-5 flex flex-col min-w-0">
          <CardTitle title="Pending approvals" right={
            <span className="chip" style={pendingApprovals.length > 0
              ? { background: 'var(--sev-warning-bg)', color: 'var(--sev-warning-fg)', border: '1px solid var(--sev-warning-border)' }
              : { background: 'var(--sev-neutral-bg)', color: 'var(--sev-neutral-fg)', border: '1px solid var(--sev-neutral-border)' }}>
              {pendingApprovals.length} waiting
            </span>
          } />
          <div className="flex-1 -mx-1.5 px-1.5 overflow-y-auto max-h-[236px]">
            {approvals.isLoading && <Skeleton style={{ height: 120 }} className="w-full" />}
            {pendingApprovals.slice(0, 4).map((a) => (
              <div key={a.id} className="py-2.5 border-b border-border/60 last:border-0">
                <div className="flex items-start gap-2">
                  <UserCheck size={14} className="mt-0.5 shrink-0" style={{ color: 'var(--sev-warning-fg)' }} />
                  <div className="min-w-0 flex-1">
                    <div className="text-[12.5px] font-medium leading-4 truncate">{a.action}</div>
                    <div className="text-[11px] text-fg-subtle mt-1 flex items-center gap-1.5 flex-wrap">
                      <SevBadge sev={a.severity as Severity} size="sm" />
                      <span className="inline-flex items-center gap-1"><Clock size={10} /> {fmtCountdown(Date.parse(a.expiresAt))}</span>
                    </div>
                  </div>
                </div>
                <div className="flex gap-1.5 mt-2 ml-6">
                  <button className="btn btn-xs btn-secondary" onClick={() => navigate('/tasks')}>Review</button>
                </div>
              </div>
            ))}
            {!approvals.isLoading && pendingApprovals.length === 0 && (
              <p className="text-[12px] text-fg-subtle px-1 py-6 text-center">No pending approvals - all clear.</p>
            )}
          </div>
          <button className="btn btn-ghost btn-xs mt-2 -ml-2 self-start" onClick={() => navigate('/tasks')}>
            View all approvals <ArrowRight size={12} />
          </button>
        </div>
      </div>

      {/* ---- Row 3: operational summaries ---- */}
      <div className="grid grid-cols-1 xl:grid-cols-3 gap-4">
        {/* Severity distribution */}
        <div className="card p-5 min-w-0">
          <CardTitle title="Alert severity" sub={`${windowAlerts.length} in the last ${RANGES.find((r) => r.id === range)!.label}`} />
          {alerts.isLoading ? (
            <div className="space-y-3">{[...Array(5)].map((_, i) => <Skeleton key={i} style={{ height: 14 }} className="w-full" />)}</div>
          ) : (
            <div className="space-y-2.5">
              {sevCounts.map(({ sev, count }) => (
                <div key={sev} className="flex items-center gap-2.5">
                  <span className="w-[86px] shrink-0 text-[12px] text-fg-muted">{sev === 'info' ? 'Informational' : sev[0].toUpperCase() + sev.slice(1)}</span>
                  <Progress value={(count / maxSev) * 100} color={SEV_BAR_COLORS[sev]} className="flex-1" />
                  <span className="text-[12px] w-7 text-right text-fg-muted tabnum">{count}</span>
                </div>
              ))}
            </div>
          )}
          <button className="btn btn-ghost btn-xs mt-4 -ml-2" onClick={() => navigate('/alerts')}>Open alert inbox <ArrowRight size={12} /></button>
        </div>

        {/* Integration health */}
        <div className="card p-5 min-w-0">
          <CardTitle title="Integration health" right={
            <span className="text-[11.5px] text-fg-subtle">
              {(integrationRows.filter((i) => i.healthStatus === 'healthy').length)} healthy of {integrationRows.length}
            </span>
          } />
          {integrations.isLoading ? (
            <div className="space-y-2.5">{[...Array(5)].map((_, i) => <Skeleton key={i} style={{ height: 20 }} className="w-full" />)}</div>
          ) : (
            <div className="space-y-0.5 max-h-[196px] overflow-y-auto -mx-2 px-2">
              {integrationRows.slice(0, 7).map((i) => {
                const tone = i.healthStatus === 'healthy' ? 'success' : i.healthStatus === 'degraded' ? 'pending' : 'critical'
                return (
                  <button key={i.key} onClick={() => navigate('/integrations')}
                    className="w-full flex items-center gap-2.5 text-[12.5px] py-1.5 px-1.5 -mx-1.5 rounded-md hover:bg-hover transition-colors text-left cursor-pointer">
                    <Dot color={toneBg(tone)} />
                    <span className="flex-1 truncate text-fg-muted">{i.name}</span>
                    <span className="id-mono text-fg-subtle">{i.healthLatencyMs != null ? `${i.healthLatencyMs}ms` : '-'}</span>
                    <span className="chip" style={{ background: `color-mix(in srgb, ${toneBg(tone)} 12%, transparent)`, color: toneFg(tone) }}>
                      {i.healthStatus}
                    </span>
                  </button>
                )
              })}
              {integrationRows.length === 0 && <p className="text-[12px] text-fg-subtle py-4 text-center">No integrations configured.</p>}
            </div>
          )}
          <button className="btn btn-ghost btn-xs mt-3 -ml-2" onClick={() => navigate('/integrations')}>All integrations <ArrowRight size={12} /></button>
        </div>

        {/* Active executions */}
        <div className="card p-5 min-w-0">
          <CardTitle title="Active executions" right={<span className="text-[11.5px] text-fg-subtle">{active.length} in flight</span>} />
          {executions.isLoading ? (
            <div className="space-y-2.5">{[...Array(4)].map((_, i) => <Skeleton key={i} style={{ height: 26 }} className="w-full" />)}</div>
          ) : (
            <div className="space-y-1 max-h-[196px] overflow-y-auto -mx-2 px-2">
              {active.slice(0, 6).map((e: ExecutionDTO) => {
                const total = e.nodesTotal ?? e.nodeRuns?.length ?? 0
                const done = e.nodesSucceeded ?? e.nodeRuns?.filter((n) => n.status === 'succeeded').length ?? 0
                const elapsed = e.startedAt ? (e.endedAt ? Date.parse(e.endedAt) : Date.now()) - Date.parse(e.startedAt) : undefined
                return (
                  <button key={e.id} onClick={() => navigate('/executions')}
                    className="w-full flex items-center gap-2.5 py-1.5 px-1.5 -mx-0.5 rounded-md hover:bg-hover transition-colors text-left cursor-pointer group">
                    <Dot color={e.status === 'waiting_approval' ? 'var(--sev-warning)' : 'var(--sev-info)'} pulse={e.status === 'running'} />
                    <span className="min-w-0 flex-1">
                      <span className="block text-[12.5px] font-medium truncate group-hover:text-accent transition-colors">{e.playbookName}</span>
                      <span className="block text-[10.5px] text-fg-subtle id-mono truncate">
                        {e.id.slice(0, 8)}{total > 0 && <> · {done}/{total} nodes</>}{elapsed != null && <> · {fmtDur(elapsed)}</>}
                      </span>
                      {total > 0 && <Progress value={(done / total) * 100} className="mt-1 max-w-[140px]" />}
                    </span>
                    <ExecBadge status={e.status as never} />
                  </button>
                )
              })}
              {active.length === 0 && <p className="text-[12px] text-fg-subtle py-4 text-center">No active executions.</p>}
            </div>
          )}
          <button className="btn btn-ghost btn-xs mt-3 -ml-2" onClick={() => navigate('/executions')}>Execution history <ArrowRight size={12} /></button>
        </div>
      </div>

      {/* ---- Row 4: recent incidents ---- */}
      <div className="card min-w-0">
        <div className="flex items-center justify-between px-5 py-4 border-b border-border">
          <CardTitle title="Recent incidents" />
          <button className="btn btn-ghost btn-xs" onClick={() => navigate('/incidents')}>All incidents <ArrowRight size={12} /></button>
        </div>
        {incidentsAll.isLoading ? (
          <div className="p-5 space-y-3">{[...Array(4)].map((_, i) => <Skeleton key={i} style={{ height: 24 }} className="w-full" />)}</div>
        ) : (
          <DataTable columns={incidentCols} rows={incidentsAll.data?.items ?? []}
            onRowClick={(inc) => navigate(`/incidents/${inc.id}`)}
            empty={<EmptyState title="No incidents yet" body="Incidents appear here as alerts are correlated or created manually." />} />
        )}
      </div>
    </div>
  )
}

function rank(s: string): number {
  return s === 'critical' ? 0 : s === 'high' ? 1 : s === 'medium' ? 2 : s === 'low' ? 3 : 4
}
