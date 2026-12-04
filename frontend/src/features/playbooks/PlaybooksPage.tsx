import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Play, Workflow, Download, Upload, LayoutGrid, List, CircleCheck, Clock, Settings2 } from 'lucide-react'
import { useUi } from '../../stores/ui'
import { usePlaybooks } from '../../api/hooks'
import { setPlaybookEnabled, runPlaybook } from '../../api/endpoints'
import { DataTable, type Column } from '../../components/DataTable'
import { Toggle, Modal, Progress, SimBadge, PageHeader, CardTitle } from '../../components/ui'
import { fmtRel, fmtDur, download } from '../../lib/utils'
import type { PlaybookSummary } from '../../api/endpoints'

export function PlaybooksPage() {
  const { toast } = useUi()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { data, isLoading } = usePlaybooks()
  const [view, setView] = useState<'table' | 'cards'>('cards')
  const [templatesOpen, setTemplatesOpen] = useState(false)
  const [filter, setFilter] = useState('')

  const playbooks = data?.items ?? []
  const visible = playbooks.filter((p) => p.name.toLowerCase().includes(filter.toLowerCase()))

  const toggleMut = useMutation({
    mutationFn: (p: PlaybookSummary) => setPlaybookEnabled(p.id, !p.enabled),
    onSuccess: (_d, p) => {
      toast(`${p.name} ${p.enabled ? 'disabled' : 'enabled'}`)
      void queryClient.invalidateQueries({ queryKey: ['playbooks'] })
    },
  })

  const runMut = useMutation({
    mutationFn: (p: PlaybookSummary) => runPlaybook(p.id),
    onSuccess: (execId, p) => {
      toast(`${p.name} started — execution ${execId.slice(0, 8)}… queued on the DAG engine`)
      void queryClient.invalidateQueries({ queryKey: ['executions'] })
      navigate('/executions')
    },
    onError: (e) => toast(e instanceof Error ? e.message : 'run failed', 'error'),
  })

  function exportPb(p: PlaybookSummary) {
    download(`${p.name.toLowerCase().replace(/\s+/g, '-')}-v${p.version}.json`, JSON.stringify({
      name: p.name, version: p.version, category: p.category, description: p.description,
      note: 'Metadata export — full graph export lands with the Phase 3 builder save API.',
    }, null, 2))
    toast(`Exported ${p.name} v${p.version}`)
  }

  function importPb(e: React.ChangeEvent<HTMLInputElement>) {
    const f = e.target.files?.[0]
    if (!f) return
    toast(`POST /playbooks + /versions compiles & validates graphs — wire-up lands in Phase 3`, 'info')
    e.target.value = ''
  }

  const columns: Column<PlaybookSummary>[] = [
    { key: 'name', header: 'Playbook', sort: (a, b) => a.name.localeCompare(b.name),
      render: (p) => (
        <div>
          <div className="font-medium text-[13px]">{p.name}</div>
          <div className="text-[11px] text-fg-subtle max-w-[380px] truncate">{p.description}</div>
        </div>
      ) },
    { key: 'category', header: 'Category', width: '110px', render: (p) => <span className="chip border-border bg-panel-2 text-fg-muted">{p.category}</span> },
    { key: 'version', header: 'Version', width: '70px', sort: (a, b) => a.version - b.version,
      render: (p) => <span className="id-mono">v{p.version}<span className="text-fg-subtle"> ({p.versionCount})</span></span> },
    { key: 'enabled', header: 'Enabled', width: '70px', render: (p) => <Toggle checked={p.enabled} onChange={() => toggleMut.mutate(p)} /> },
    { key: 'runs', header: 'Runs', width: '64px', sort: (a, b) => a.runs - b.runs, render: (p) => <span className="tabnum">{p.runs}</span> },
    { key: 'successRate', header: 'Success', width: '120px', sort: (a, b) => a.successRate - b.successRate,
      render: (p) => (
        <div className="flex items-center gap-2">
          <Progress value={p.successRate} className="w-16" color={p.successRate > 95 ? 'var(--sev-success)' : p.successRate > 90 ? 'var(--sev-pending)' : p.successRate === 0 ? 'var(--sev-neutral)' : 'var(--sev-critical)'} />
          <span className="tabnum text-[12px] text-fg-muted">{p.runs ? `${p.successRate.toFixed(1)}%` : '—'}</span>
        </div>
      ) },
    { key: 'avgMs', header: 'Avg time', width: '70px', sort: (a, b) => (a.avgMs ?? 0) - (b.avgMs ?? 0),
      render: (p) => <span className="tabnum text-fg-muted">{p.avgMs ? fmtDur(p.avgMs) : '—'}</span> },
    { key: 'lastRun', header: 'Last run', width: '90px', headerClassName: 'text-right', className: 'text-right',
      render: (p) => <span className="text-[12px] text-fg-subtle tabnum">{p.lastRun ? fmtRel(p.lastRun) : 'never'}</span> },
    { key: 'actions', header: '', width: '150px',
      render: (p) => (
        <div className="flex gap-1" onClick={(e) => e.stopPropagation()}>
          <button className="btn btn-xs btn-secondary" title="Configure in builder" aria-label={`Configure ${p.name} in the workflow builder`} onClick={() => navigate(`/builder?playbook=${p.id}`)}><Settings2 size={12} /></button>
          <button className="btn btn-xs btn-secondary" title="Run now" aria-label={`Run ${p.name} now`} disabled={runMut.isPending} onClick={() => runMut.mutate(p)}><Play size={12} /></button>
          <button className="btn btn-xs btn-secondary" title="Export metadata" aria-label={`Export ${p.name} metadata`} onClick={() => exportPb(p)}><Download size={12} /></button>
        </div>
      ) },
  ]

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Playbooks"
        description="Response workflows compiled to validated DAGs — enable, run and track them from here."
      >
        <button className="btn btn-secondary" onClick={() => setTemplatesOpen(true)}><LayoutGrid size={14} /> Templates</button>
        <label className="btn btn-secondary cursor-pointer"><Upload size={14} /> Import<input type="file" accept=".json" className="hidden" onChange={importPb} /></label>
        <button className="btn btn-primary" onClick={() => navigate('/builder')}><Workflow size={14} /> New playbook</button>
        <button className="btn btn-ghost btn-icon" onClick={() => setView((v) => (v === 'cards' ? 'table' : 'cards'))} aria-label="Toggle view">
          {view === 'cards' ? <List size={16} /> : <LayoutGrid size={16} />}
        </button>
      </PageHeader>

      <div className="flex flex-wrap items-center gap-2">
        <input className="input w-60" placeholder="Filter playbooks…" value={filter} onChange={(e) => setFilter(e.target.value)} aria-label="Filter playbooks" />
        <span className="text-[12px] text-fg-subtle">
          {isLoading ? 'loading…' : `${playbooks.filter((p) => p.enabled).length} of ${playbooks.length} enabled · live engine`}
        </span>
      </div>

      {view === 'table' ? (
        <div className="card"><DataTable columns={columns} rows={visible} /></div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
          {visible.map((p) => (
            <div key={p.id} className="card p-5 flex flex-col hover:border-border-strong transition-colors">
              <CardTitle
                title={p.name}
                sub={<span><span className="id-mono">v{p.version}</span> · {p.category} · {p.versionCount} version{p.versionCount === 1 ? '' : 's'}</span>}
                right={<Toggle checked={p.enabled} onChange={() => toggleMut.mutate(p)} />}
              />
              <p className="text-[12px] text-fg-muted leading-[1.45] mb-3 line-clamp-2">{p.description}</p>
              <div className="grid grid-cols-3 gap-2 text-center mb-3">
                <div className="rounded-md bg-panel-2 border border-border/60 py-1.5">
                  <div className="text-[15px] font-semibold tabnum">{p.runs}</div>
                  <div className="text-[10px] text-fg-subtle uppercase tracking-wide">runs</div>
                </div>
                <div className="rounded-md bg-panel-2 border border-border/60 py-1.5">
                  <div className="text-[15px] font-semibold tabnum" style={{ color: 'var(--sev-success-fg)' }}>{p.runs ? `${p.successRate.toFixed(0)}%` : '—'}</div>
                  <div className="text-[10px] text-fg-subtle uppercase tracking-wide">success</div>
                </div>
                <div className="rounded-md bg-panel-2 border border-border/60 py-1.5">
                  <div className="text-[15px] font-semibold tabnum">{p.avgMs ? fmtDur(p.avgMs) : '—'}</div>
                  <div className="text-[10px] text-fg-subtle uppercase tracking-wide">avg</div>
                </div>
              </div>
              <div className="mt-auto flex items-center gap-1.5">
                <button className="btn btn-primary btn-xs flex-1" disabled={runMut.isPending} onClick={() => runMut.mutate(p)}>
                  <Play size={12} /> Run now
                </button>
                <button className="btn btn-secondary btn-xs" title="Configure in builder" aria-label={`Configure ${p.name} in the workflow builder`} onClick={() => navigate(`/builder?playbook=${p.id}`)}><Settings2 size={12} /></button>
                <button className="btn btn-secondary btn-xs" aria-label={`Export ${p.name} metadata`} onClick={() => exportPb(p)}><Download size={12} /></button>
                <span className="ml-auto text-[11px] text-fg-subtle flex items-center gap-1 tabnum"><Clock size={11} /> {p.lastRun ? fmtRel(p.lastRun) : 'never'}</span>
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Templates gallery — the real seeded playbooks */}
      <Modal open={templatesOpen} onClose={() => setTemplatesOpen(false)} title="Playbook catalog" width={760}>
        <p className="text-[12px] text-fg-subtle mb-3">
          Every playbook compiles to a validated DAG before activation. Simulated response nodes are audited and never contact live systems.
        </p>
        <div className="grid md:grid-cols-2 gap-2 max-h-[440px] overflow-y-auto">
          {playbooks.map((p) => (
            <div key={p.id} className="card p-4 flex flex-col hover:border-accent/40 transition-colors">
              <div className="flex items-center gap-2 mb-1">
                <h4 className="text-[13px] font-semibold flex-1 truncate">{p.name}</h4>
                {p.enabled ? <CircleCheck size={13} className="shrink-0 text-[color:var(--sev-success-fg)]" /> : <Clock size={13} className="text-fg-subtle shrink-0" />}
              </div>
              <p className="text-[11.5px] text-fg-subtle leading-4 mb-2 line-clamp-2">{p.description}</p>
              <div className="flex items-center gap-2 mt-auto">
                <span className="chip border-border bg-panel-2 text-fg-subtle">{p.category}</span>
                <SimBadge title="Response nodes inside run in simulation mode" />
                <button className="btn btn-xs btn-primary ml-auto" disabled={runMut.isPending}
                  onClick={() => { setTemplatesOpen(false); runMut.mutate(p) }}>Run</button>
              </div>
            </div>
          ))}
        </div>
      </Modal>
    </div>
  )
}
