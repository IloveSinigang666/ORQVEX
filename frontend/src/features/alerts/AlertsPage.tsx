import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Search, Download, Upload, Play, FolderPlus, Link2, Copy, Braces, FileText, Terminal } from 'lucide-react'
import { useUi } from '../../stores/ui'
import { useAlerts, useAlertDetail, useAlertSources, useIncidents, useUsers, usePlaybooks } from '../../api/hooks'
import { assignAlert, setAlertStatus, createIncident, linkAlert, runPlaybook, enrichAlert } from '../../api/endpoints'
import { DataTable, type Column } from '../../components/DataTable'
import {
  SevBadge, AlertStatusBadge, SourceChip, Avatar, Drawer, Tabs, KV, EmptyState,
  SimBadge, LogConsole, PageHeader, CardTitle, toneFg,
} from '../../components/ui'
import { fmtDateTime, fmtRel, prettyJson } from '../../lib/utils'
import { exportText, toCsv } from '../../lib/export'
import type { Alert, Indicator, EvidenceItem, AlertStatus } from '../../mock/types'

const ANALYST_ROLES = ['analyst', 'admin', 'approver']

export function AlertsPage() {
  const { toast } = useUi()
  const [q, setQ] = useState('')
  const [sev, setSev] = useState('all')
  const [status, setStatus] = useState('all')
  const [source, setSource] = useState('all')
  const [selectedId, setSelectedId] = useState<string | null>(null)

  const filter = {
    severity: sev === 'all' ? undefined : sev,
    status: status === 'all' ? undefined : status,
    source: source === 'all' ? undefined : source,
    q: q || undefined,
    limit: 200,
  }
  const { data, isLoading } = useAlerts(filter)
  const { data: sources } = useAlertSources()

  const rows = data?.items ?? []

  const columns: Column<Alert>[] = [
    { key: 'receivedAt', header: 'Received', width: '92px', sort: (a, b) => a.receivedAt - b.receivedAt,
      className: 'text-right', headerClassName: 'text-right',
      render: (a) => <span className="text-[12px] text-fg-subtle" title={fmtDateTime(a.receivedAt)}>{fmtRel(a.receivedAt)}</span> },
    { key: 'severity', header: 'Sev', width: '82px', sort: (a, b) => severityRank(a.severity) - severityRank(b.severity),
      render: (a) => <div className="flex items-center gap-1.5"><SevBadge sev={a.severity} size="sm" />{a.correlationId && <Link2 size={11} className="text-fg-subtle" aria-label="correlated" />}</div> },
    { key: 'title', header: 'Alert', sort: (a, b) => a.title.localeCompare(b.title),
      render: (a) => (
        <div className="min-w-0">
          <div className="font-medium text-[13px] truncate max-w-[420px]">{a.title}</div>
          <div className="text-[11px] text-fg-subtle flex gap-2">
            <span className="id-mono" title={a.id}>{a.id.slice(0, 8)}…</span>
            <span>{a.category}</span>
            {a.status === 'duplicate' && <span className="text-fg-subtle italic">duplicate</span>}
          </div>
        </div>
      ) },
    { key: 'source', header: 'Source', width: '150px',
      render: (a) => <SourceChip type={a.sourceType} name={a.source} /> },
    { key: 'asset', header: 'Asset', width: '130px',
      render: (a) => <span className="id-mono text-fg-muted">{a.asset.hostname ?? '-'}</span> },
    { key: 'indicators', header: 'IOCs', width: '56px', sort: (a, b) => a.indicators.length - b.indicators.length,
      render: (a) => <span className="tabnum text-[12px] text-fg-muted">{a.indicators.length}</span> },
    { key: 'status', header: 'Status', width: '96px', render: (a) => <AlertStatusBadge status={a.status} /> },
    { key: 'assignee', header: 'Assignee', width: '44px', render: (a) => <Avatar name={a.assignee} /> },
  ]

  async function exportJson() {
    // Desktop: native save dialog. Web: blob download. Same call site.
    const saved = await exportText('soar-alerts-export.json', JSON.stringify(rows, null, 2), 'application/json')
    if (saved) toast(`Exported ${rows.length} alerts - ${saved}`)
  }

  async function exportCsv() {
    const csv = toCsv(rows as unknown as Array<Record<string, unknown>>, [
      { key: 'receivedAt', header: 'receivedAt' },
      { key: 'severity', header: 'severity' },
      { key: 'status', header: 'status' },
      { key: 'title', header: 'title' },
      { key: 'source', header: 'source' },
      { key: 'category', header: 'category' },
      { key: 'duplicateCount', header: 'duplicates' },
      { key: 'id', header: 'id' },
    ])
    const saved = await exportText('soar-alerts-export.csv', csv, 'text/csv')
    if (saved) toast(`Exported ${rows.length} alerts - ${saved}`)
  }

  function importJson(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    if (!file) return
    toast(`POST /alerts/import validates & normalizes batches - ${file.name} ready to import`, 'info')
    e.target.value = ''
  }

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader title="Alerts" description="Triage the inbound alert stream - search, filter by severity, status and source, then drill into any alert.">
        <div className="relative">
          <Search size={14} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-subtle" />
          <input className="input w-64 pl-7" placeholder="Search title, host, IOC..." value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <select className="input w-32" value={sev} onChange={(e) => setSev(e.target.value)} aria-label="Severity filter">
          <option value="all">All severities</option>
          {['critical', 'high', 'medium', 'low', 'info'].map((s) => <option key={s} value={s}>{s}</option>)}
        </select>
        <select className="input w-32" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Status filter">
          <option value="all">All statuses</option>
          {['new', 'assigned', 'escalated', 'closed', 'duplicate'].map((s) => <option key={s} value={s}>{s}</option>)}
        </select>
        <select className="input w-44" value={source} onChange={(e) => setSource(e.target.value)} aria-label="Source filter">
          <option value="all">All sources</option>
          {(sources ?? []).map((s) => <option key={s} value={s}>{s}</option>)}
        </select>
        <span className="text-[11.5px] text-fg-subtle tabnum">
          {isLoading ? 'loading...' : `${data?.total ?? 0} alerts (live API)`}
        </span>
        <div className="ml-auto flex gap-2">
          <button className="btn btn-secondary" onClick={() => void exportCsv()}><Download size={14} /> CSV</button>
          <button className="btn btn-secondary" onClick={() => void exportJson()}><Download size={14} /> Export</button>
          <label className="btn btn-secondary cursor-pointer">
            <Upload size={14} /> Import JSON
            <input type="file" accept=".json" className="hidden" onChange={importJson} />
          </label>
        </div>
      </PageHeader>

      <div className="card">
        <DataTable columns={columns} rows={rows} initialSortKey="receivedAt" initialSortDir="desc" onRowClick={(a) => setSelectedId(a.id)} dense />
      </div>

      {selectedId && <AlertDrawer alertId={selectedId} onClose={() => setSelectedId(null)} />}
    </div>
  )
}

function severityRank(s: Alert['severity']) {
  return { critical: 0, high: 1, medium: 2, low: 3, info: 4 }[s]
}

/** Enrichment verdict → semantic tone var prefix (malicious/suspicious/else clean). */
const VERDICT_TONE: Record<string, string> = { malicious: 'critical', suspicious: 'warning' }

function AlertDrawer({ alertId, onClose }: { alertId: string; onClose: () => void }) {
  const { toast } = useUi()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { data: alert } = useAlertDetail(alertId)
  const { data: users } = useUsers()
  const { data: openIncidents } = useIncidents({ status: 'open', limit: 30 })
  const { data: playbooks } = usePlaybooks()

  const [tab, setTab] = useState('details')
  const [runPb, setRunPb] = useState('')
  const [linkTo, setLinkTo] = useState('')

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['alerts'] })
    void queryClient.invalidateQueries({ queryKey: ['alert', alertId] })
    void queryClient.invalidateQueries({ queryKey: ['incidents'] })
    void queryClient.invalidateQueries({ queryKey: ['audit'] })
  }

  const assignMut = useMutation({
    mutationFn: (assigneeId: string) => assignAlert(alertId, assigneeId),
    onSuccess: (_d, assigneeId) => {
      const u = users?.find((x) => x.id === assigneeId)
      toast(`Alert assigned to ${u?.name ?? assigneeId}`)
      invalidate()
    },
    onError: (e) => toast(e instanceof Error ? e.message : 'assign failed', 'error'),
  })

  const statusMut = useMutation({
    mutationFn: (status: AlertStatus) => setAlertStatus(alertId, status),
    onSuccess: () => invalidate(),
    onError: (e) => toast(e instanceof Error ? e.message : 'status update failed', 'error'),
  })

  const createIncMut = useMutation({
    mutationFn: () => createIncident({ title: alert?.title ?? 'New incident', alertIds: [alertId] }),
    onSuccess: (inc) => {
      toast(`Incident ${inc.ref} created from alert`)
      invalidate()
      onClose()
      navigate(`/incidents/${inc.id}`)
    },
    onError: (e) => toast(e instanceof Error ? e.message : 'create incident failed', 'error'),
  })

  const linkMut = useMutation({
    mutationFn: (incidentId: string) => linkAlert(incidentId, alertId),
    onSuccess: () => { toast('Alert linked to case'); setLinkTo(''); invalidate() },
    onError: (e) => toast(e instanceof Error ? e.message : 'link failed', 'error'),
  })

  const runExecMut = useMutation({
    mutationFn: (playbookId: string) => runPlaybook(playbookId, alertId),
    onSuccess: (execId) => {
      toast(`Playbook started - execution ${execId.slice(0, 8)} queued on the DAG engine`)
      setRunPb('')
      void queryClient.invalidateQueries({ queryKey: ['executions'] })
    },
    onError: (e) => toast(e instanceof Error ? e.message : 'run failed', 'error'),
  })

  const enrichMut = useMutation({
    mutationFn: () => enrichAlert(alertId),
    onSuccess: (res) => {
      toast(`${res.enriched} indicator(s) enriched via connector framework`)
      void queryClient.invalidateQueries({ queryKey: ['alert', alertId] })
      void queryClient.invalidateQueries({ queryKey: ['audit'] })
    },
    onError: (e) => toast(e instanceof Error ? e.message : 'enrichment failed', 'error'),
  })

  if (!alert) {
    return (
      <Drawer open onClose={onClose} title="Loading alert...">
        <div className="p-4 text-[12px] text-fg-subtle">Fetching from API...</div>
      </Drawer>
    )
  }

  const analysts = (users ?? []).filter((u) => ANALYST_ROLES.includes(u.role))
  const relatedPlaybooks = (playbooks?.items ?? []).filter((p) => p.enabled)

  return (
    <Drawer open onClose={onClose} width={640}
      title={<span className="flex items-center gap-2">{alert.title} {alert.correlationId && <SimBadge title="Correlated alert group" />}</span>}
      subtitle={<span className="id-mono">{alert.id.slice(0, 8)}… - from {alert.source} - ref {alert.sourceRef || '-'}</span>}>
      <div className="px-4 py-3 border-b border-border flex flex-wrap items-center gap-2">
        <SevBadge sev={alert.severity} />
        <AlertStatusBadge status={alert.status} />
        <span className="text-[11px] text-fg-subtle">confidence {alert.confidence}%</span>
        <div className="ml-auto flex items-center gap-1.5">
          <select className="input h-7 w-36 text-[12px]" value={users?.find((u) => u.name === alert.assignee)?.id ?? ''} aria-label="Assign analyst"
            onChange={(e) => assignMut.mutate(e.target.value)}>
            <option value="">Unassigned</option>
            {analysts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </select>
          <select className="input h-7 w-52 text-[12px]" value={runPb} onChange={(e) => setRunPb(e.target.value)} aria-label="Choose playbook">
            <option value="">Run playbook...</option>
            {relatedPlaybooks.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
          <button className="btn btn-primary btn-xs" disabled={!runPb || runExecMut.isPending}
            onClick={() => runExecMut.mutate(runPb)}>
            <Play size={12} /> Run
          </button>
        </div>
      </div>

      <div className="px-4 py-2.5 border-b border-border flex flex-wrap gap-1.5">
        <button className="btn btn-xs btn-secondary" disabled={createIncMut.isPending} onClick={() => createIncMut.mutate()}>
          <FolderPlus size={12} /> Create incident
        </button>
        <div className="flex items-center gap-1">
          <select className="input h-6 w-44 text-[11.5px]" value={linkTo} onChange={(e) => setLinkTo(e.target.value)} aria-label="Link to incident">
            <option value="">Link to incident...</option>
            {(openIncidents?.items ?? []).map((i) => <option key={i.id} value={i.id}>{i.ref} - {i.title.slice(0, 32)}</option>)}
          </select>
          <button className="btn btn-xs btn-secondary" disabled={!linkTo || linkMut.isPending}
            onClick={() => linkMut.mutate(linkTo)}>
            <Link2 size={12} /> Link
          </button>
        </div>
        <button className="btn btn-xs btn-secondary" onClick={() => statusMut.mutate('duplicate')}>
          <Copy size={12} /> Mark duplicate
        </button>
        <button className="btn btn-xs btn-secondary" onClick={() => statusMut.mutate('closed')}>Close</button>
        <button className="btn btn-xs btn-primary ml-auto" disabled={enrichMut.isPending} onClick={() => enrichMut.mutate()}>
          <Braces size={12} /> {enrichMut.isPending ? 'Enriching...' : 'Enrich indicators'}
        </button>
      </div>

      <div className="px-4 pt-2">
        <Tabs active={tab} onChange={setTab} tabs={[
          { id: 'details', label: 'Details' },
          { id: 'indicators', label: 'Indicators', count: alert.indicators.length },
          { id: 'evidence', label: 'Evidence', count: alert.evidence.length },
          { id: 'raw', label: 'Raw event' },
        ]} />
      </div>

      <div className="p-4">
        {tab === 'details' && (
          <div>
            <CardTitle title="Alert details" sub={alert.category} />
            <p className="text-[13px] text-fg-muted leading-5 mb-3">{alert.description}</p>
            <KV k="Received" v={`${fmtDateTime(alert.receivedAt)} (${fmtRel(alert.receivedAt)})`} />
            <KV k="Source timestamp" v={fmtDateTime(alert.sourceTs)} mono />
            <KV k="Source" v={`${alert.source} (${alert.sourceType})`} />
            <KV k="Correlation ID" v={alert.correlationId ?? '-'} mono />
            <KV k="Dedup key" v={alert.dedupKey} mono />
            <KV k="Asset" v={alert.asset.hostname ? `${alert.asset.hostname} - ${alert.asset.ip ?? '-'} - ${alert.asset.os ?? '-'}` : '-'} mono />
            <KV k="Business owner" v={alert.asset.owner ?? '-'} />
            <KV k="Labels" v={<span className="flex gap-1 flex-wrap">{alert.labels.map((l) => <span key={l} className="chip border-border bg-panel-2">{l}</span>)}</span>} />
          </div>
        )}

        {tab === 'indicators' && (
          <div className="space-y-2">
            <CardTitle title="Indicators" sub={`${alert.indicators.length} extracted from the source event`} />
            {alert.indicators.map((ind) => (
              <IndicatorRow key={ind.id} ind={ind} onEnrich={() => enrichMut.mutate()} enriching={enrichMut.isPending} />
            ))}
            {alert.indicators.length === 0 && <EmptyState title="No indicators on this alert" />}
          </div>
        )}

        {tab === 'evidence' && (
          <div className="space-y-2">
            <CardTitle title="Evidence" sub={`${alert.evidence.length} item(s) attached`} />
            {alert.evidence.map((ev) => <EvidenceCard key={ev.id} ev={ev} />)}
            {alert.evidence.length === 0 && <EmptyState title="No evidence attached" />}
          </div>
        )}

        {tab === 'raw' && (
          <div>
            <CardTitle title="Raw event" sub="Normalized payload as ingested" />
            <LogConsole lines={JSON.stringify(
            { id: alert.id, dedup_key: alert.dedupKey, source: { name: alert.source, type: alert.sourceType, ref: alert.sourceRef }, severity: alert.severity, category: alert.category, asset: alert.asset, indicators: alert.indicators.map((i) => ({ type: i.type, value: i.value, confidence: i.confidence })) },
            null, 2).split('\n')} />
          </div>
        )}
      </div>
    </Drawer>
  )
}

function IndicatorRow({ ind, onEnrich, enriching }: { ind: Indicator; onEnrich: () => void; enriching: boolean }) {
  const [copied, setCopied] = useState(false)
  const enrichment = (ind as Indicator & { enrichment?: { verdict: string; sources?: string[] } }).enrichment
  const verdictTone = VERDICT_TONE[enrichment?.verdict ?? ''] ?? 'success'
  return (
    <div className="card px-3 py-2 flex items-center gap-3">
      <span className="chip border-border bg-panel-2 text-fg-muted w-20 justify-center">{ind.type}</span>
      <span className="id-mono flex-1 truncate" title={ind.value}>{ind.value}</span>
      <span className="text-[11px] text-fg-subtle">conf {ind.confidence}% - TLP:{ind.tlp}</span>
      {enrichment ? (
        <span className="chip"
          style={{
            background: `var(--sev-${verdictTone}-bg)`,
            color: `var(--sev-${verdictTone}-fg)`,
            border: `1px solid var(--sev-${verdictTone}-border)`,
          }}
          title={`sources: ${(enrichment.sources ?? []).join(', ')}`}>
          {enrichment.verdict}
        </span>
      ) : (
        <button className="btn btn-xs btn-secondary" disabled={enriching} onClick={onEnrich}><Braces size={11} /> Enrich</button>
      )}
      <button className="text-fg-subtle hover:text-fg cursor-pointer" aria-label="Copy indicator"
        onClick={() => { void navigator.clipboard?.writeText(ind.value).catch(() => {}); setCopied(true); setTimeout(() => setCopied(false), 1200) }}>
        {copied ? <span className="text-[12px] leading-none" style={{ color: toneFg('success') }}>ok</span> : <Copy size={14} />}
      </button>
    </div>
  )
}

function EvidenceCard({ ev }: { ev: EvidenceItem }) {
  const [open, setOpen] = useState(false)
  const icon = ev.kind === 'log_excerpt' ? <Terminal size={14} /> : ev.kind === 'file' ? <FileText size={14} /> : <Braces size={14} />
  return (
    <div className="card">
      <button className="w-full flex items-center gap-2.5 px-3 py-2 text-left cursor-pointer" onClick={() => setOpen((o) => !o)}>
        <span className="text-fg-subtle">{icon}</span>
        <span className="flex-1 min-w-0">
          <span className="block text-[12.5px] font-medium truncate">{ev.name}</span>
          <span className="block text-[10.5px] text-fg-subtle font-mono">{ev.kind} - {ev.size} - {fmtDateTime(ev.capturedAt)}</span>
        </span>
        <span className="text-[11px] text-fg-subtle">{open ? 'hide' : 'view'}</span>
      </button>
      {open && ev.preview && <pre className="font-mono text-[11px] leading-4 bg-panel-2 border-t border-border rounded-b-lg p-3 overflow-x-auto whitespace-pre-wrap">{prettyJson(ev.preview)}</pre>}
      {open && !ev.preview && <div className="px-3 py-2 text-[12px] text-fg-subtle border-t border-border">Binary content - stored in evidence vault (Phase 5).</div>}
    </div>
  )
}
