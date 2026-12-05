import { useState, type CSSProperties } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  Search, Plus, StickyNote, ListTodo, Paperclip, Link2, FileText, CircleCheck,
  CircleAlert, Zap, ShieldCheck, FolderKanban, Download, CircleDot, LoaderCircle,
} from 'lucide-react'
import { useUi } from '../../stores/ui'
import { useIncidents, useIncidentDetail, useUsers, useAlerts } from '../../api/hooks'
import {
  updateIncident, addIncidentNote, addIncidentTask, setTaskDone,
  addIncidentEvidence, linkAlert, fetchIncidentReport,
} from '../../api/endpoints'
import { SevBadge, IncidentBadge, Avatar, Tabs, Modal, EmptyState, CardTitle, toneFg } from '../../components/ui'
import { fmtDateTime, fmtRel, cn, download, prettyJson } from '../../lib/utils'
import type { IncidentStatus } from '../../mock/types'

const STATUSES: IncidentStatus[] = ['new', 'triage', 'investigating', 'contained', 'eradicated', 'recovered', 'closed']
const ANALYST_ROLES = ['analyst', 'admin', 'approver']

const TL_ICON = { auto: Zap, note: StickyNote, status: CircleDot, task: ListTodo, evidence: Paperclip, approval: ShieldCheck }

const TL_ICON_STYLE: Record<string, CSSProperties | undefined> = {
  auto: { background: 'var(--sev-info-bg)', borderColor: 'var(--sev-info-border)', color: 'var(--sev-info-fg)' },
  approval: { background: 'var(--sev-warning-bg)', borderColor: 'var(--sev-warning-border)', color: 'var(--sev-warning-fg)' },
}

export function IncidentsPage() {
  const { id } = useParams()
  const navigate = useNavigate()
  const [q, setQ] = useState('')
  const [statusFilter, setStatusFilter] = useState('open')

  const { data: list, isLoading } = useIncidents({
    status: statusFilter === 'all' || statusFilter === 'open' ? statusFilter : statusFilter,
    q: q || undefined,
  })

  const items = list?.items ?? []
  const currentId = id ?? items[0]?.id
  const { data: current } = useIncidentDetail(currentId)

  return (
    <div className="flex h-full">
      {/* List pane */}
      <div className="w-[340px] shrink-0 border-r border-border flex flex-col bg-sidebar">
        <div className="p-3 border-b border-border space-y-2">
          <div className="relative">
            <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-subtle" />
            <input className="input pl-7" placeholder="Search ref, title…" value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
          <div className="flex gap-1 flex-wrap">
            {['open', 'all', ...STATUSES.slice(0, 4)].map((s) => (
              <button key={s} onClick={() => setStatusFilter(s)} aria-pressed={statusFilter === s}
                className={cn('chip border cursor-pointer', statusFilter === s ? 'border-accent bg-accent-soft text-accent' : 'border-border bg-panel-2 text-fg-muted')}>
                {s}
              </button>
            ))}
          </div>
        </div>
        <div className="flex-1 overflow-y-auto">
          {isLoading && <div className="p-4 text-[12px] text-fg-subtle">Loading cases…</div>}
          {items.map((inc) => (
            <button key={inc.id} onClick={() => navigate(`/incidents/${inc.id}`)}
              className={cn('w-full text-left px-3.5 py-2.5 border-b border-border/50 cursor-pointer hover:bg-panel-2 transition-colors',
                currentId === inc.id && 'bg-panel-2 border-l-2 border-l-accent')}>
              <div className="flex items-center gap-2">
                <span className="id-mono text-fg-subtle">{inc.ref}</span>
                <SevBadge sev={inc.severity} size="sm" />
                <span className="ml-auto text-[10.5px] text-fg-subtle">{fmtRel(inc.updatedAt)}</span>
              </div>
              <div className="text-[12.5px] font-medium mt-0.5 truncate">{inc.title}</div>
              <div className="flex items-center gap-2 mt-1">
                <IncidentBadge status={inc.status} />
                <span className="text-[10.5px] text-fg-subtle">{inc.alertCount} alerts · {inc.openTasks} tasks</span>
                <span className="ml-auto"><Avatar name={inc.assignee} size={18} /></span>
              </div>
            </button>
          ))}
          {!isLoading && items.length === 0 && <EmptyState icon={<FolderKanban size={20} />} title="No incidents match" />}
        </div>
      </div>

      {/* Detail pane */}
      {current
        ? <IncidentDetailPane key={current.id} incident={current} />
        : (
          <div className="flex-1 flex items-center justify-center">
            {currentId ? <LoaderCircle size={18} className="animate-spin text-fg-subtle" /> : <EmptyState icon={<FolderKanban size={20} />} title="Select an incident" />}
          </div>
        )}
    </div>
  )
}

function IncidentDetailPane({ incident }: { incident: NonNullable<ReturnType<typeof useIncidentDetail>['data']> }) {
  const { toast, session } = useUi()
  const queryClient = useQueryClient()
  const { data: users } = useUsers()
  const { data: alertChoices } = useAlerts({ limit: 50 })

  const [tab, setTab] = useState('timeline')
  const [noteDraft, setNoteDraft] = useState('')
  const [taskDraft, setTaskDraft] = useState('')
  const [taskAssignee, setTaskAssignee] = useState('')
  const [reportOpen, setReportOpen] = useState(false)
  const [reportMd, setReportMd] = useState('')
  const [linkSelect, setLinkSelect] = useState('')
  const [showLink, setShowLink] = useState(false)

  const me = session?.name ?? 'analyst'
  const analysts = (users ?? []).filter((u) => ANALYST_ROLES.includes(u.role))
  const linkedAlerts = incident.alerts ?? []
  const ageH = ((Date.now() - incident.createdAt) / 3_600_000).toFixed(1)

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['incident', incident.id] })
    void queryClient.invalidateQueries({ queryKey: ['incidents'] })
    void queryClient.invalidateQueries({ queryKey: ['alerts'] })
    void queryClient.invalidateQueries({ queryKey: ['audit'] })
  }

  const statusMut = useMutation({
    mutationFn: (patch: { status?: string; assigneeId?: string }) => updateIncident(incident.id, patch),
    onSuccess: () => invalidate(),
    onError: (e) => toast(e instanceof Error ? e.message : 'update failed', 'error'),
  })

  const noteMut = useMutation({
    mutationFn: () => addIncidentNote(incident.id, noteDraft.trim()),
    onSuccess: () => { toast('Note added - audit entry created'); setNoteDraft(''); invalidate() },
    onError: (e) => toast(e instanceof Error ? e.message : 'add note failed', 'error'),
  })

  const taskMut = useMutation({
    mutationFn: () => addIncidentTask(incident.id, taskDraft.trim(), taskAssignee || undefined, 24),
    onSuccess: () => { toast('Task created'); setTaskDraft(''); invalidate() },
    onError: (e) => toast(e instanceof Error ? e.message : 'add task failed', 'error'),
  })

  const taskToggleMut = useMutation({
    mutationFn: (p: { taskId: string; done: boolean }) => setTaskDone(incident.id, p.taskId, p.done),
    onSuccess: () => invalidate(),
    onError: (e) => toast(e instanceof Error ? e.message : 'update failed', 'error'),
  })

  const evidenceMut = useMutation({
    mutationFn: () => addIncidentEvidence(incident.id, `evidence-${Date.now().toString(36)}.json`,
      JSON.stringify({ attachedBy: me, attachedAt: new Date().toISOString(), incident: incident.ref })),
    onSuccess: () => { toast('Evidence attached - audit entry created'); invalidate() },
    onError: (e) => toast(e instanceof Error ? e.message : 'attach failed', 'error'),
  })

  const linkMut = useMutation({
    mutationFn: () => linkAlert(incident.id, linkSelect),
    onSuccess: () => { toast('Alert linked to case'); setLinkSelect(''); setShowLink(false); invalidate() },
    onError: (e) => toast(e instanceof Error ? e.message : 'link failed', 'error'),
  })

  const openReport = async () => {
    setReportOpen(true)
    setReportMd('Generating…')
    try { setReportMd(await fetchIncidentReport(incident.id)) }
    catch (e) { setReportMd(e instanceof Error ? e.message : 'report failed') }
  }

  return (
    <div className="flex-1 min-w-0 overflow-y-auto bg-bg">
      {/* Header */}
      <div className="sticky top-0 z-10 bg-bg/95 backdrop-blur border-b border-border px-5 py-3">
        <div className="flex items-start gap-3">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2 flex-wrap">
              <span className="id-mono text-fg-subtle">{incident.ref}</span>
              <SevBadge sev={incident.severity} />
              <span className="chip border-border bg-panel-2 text-fg-muted font-mono">{incident.priority}</span>
            </div>
            <h2 className="text-[16px] font-semibold mt-1 leading-6">{incident.title}</h2>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <select className="input w-32" value={incident.status} aria-label="Incident status"
              onChange={(e) => { statusMut.mutate({ status: e.target.value }); toast(`${incident.ref} → ${e.target.value}`) }}>
              {STATUSES.map((s) => <option key={s} value={s}>{s}</option>)}
            </select>
            <div className="flex items-center gap-1.5">
              <Avatar name={incident.assignee} size={26} />
              <select className="input w-32" value={users?.find((u) => u.name === incident.assignee)?.id ?? ''} aria-label="Assignee"
                onChange={(e) => { statusMut.mutate({ assigneeId: e.target.value }); toast(`Assigned to ${users?.find((u) => u.id === e.target.value)?.name}`) }}>
                <option value="">unassigned</option>
                {analysts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
              </select>
            </div>
            <button className="btn btn-secondary" onClick={openReport}><FileText size={13} /> Report</button>
            {incident.status !== 'closed' && (
              <button className="btn btn-primary" onClick={() => { statusMut.mutate({ status: 'closed' }); toast(`${incident.ref} closed - closure recorded in timeline + audit`, 'info') }}>
                <CircleCheck size={13} /> Close
              </button>
            )}
          </div>
        </div>
        <div className="flex gap-5 mt-2.5 text-[11.5px] text-fg-subtle">
          <span>age <b className="text-fg-muted tabnum">{ageH}h</b></span>
          <span>{incident.alertIds.length} linked alerts</span>
          <span>{incident.tasks.filter((t) => !t.done).length}/{incident.tasks.length} tasks open</span>
          <span>{incident.evidence.length} evidence items</span>
          <span className="ml-auto">updated {fmtRel(incident.updatedAt)} · live API</span>
        </div>
      </div>

      <div className="px-5 py-4">
        <Tabs active={tab} onChange={setTab} tabs={[
          { id: 'timeline', label: 'Timeline', count: incident.timeline.length },
          { id: 'alerts', label: 'Alerts', count: incident.alertIds.length },
          { id: 'tasks', label: 'Tasks', count: incident.tasks.length },
          { id: 'evidence', label: 'Evidence', count: incident.evidence.length },
          { id: 'notes', label: 'Notes', count: incident.notes.length },
        ]} />

        <div className="pt-4">
          {tab === 'timeline' && (
            <section className="card p-5">
              <CardTitle title="Timeline" sub={`${incident.timeline.length} audit-backed entries`} />
              <div className="space-y-0">
              {incident.timeline.map((t) => {
                const Icon = TL_ICON[t.kind] ?? Zap
                return (
                  <div key={t.id} className="flex gap-3 relative pb-4 last:pb-0">
                    <div className="flex flex-col items-center">
                      <span className="flex items-center justify-center w-6 h-6 rounded-full border shrink-0 border-border bg-panel-2 text-fg-muted"
                        style={TL_ICON_STYLE[t.kind]}>
                        <Icon size={12} />
                      </span>
                      <span className="flex-1 w-px bg-border mt-1" />
                    </div>
                    <div className="min-w-0 pb-1">
                      <div className="text-[11px] text-fg-subtle flex gap-2">
                        <span className="font-mono">{fmtDateTime(t.ts)}</span>
                        <span className="font-medium text-fg-muted">{t.actor}</span>
                        <span className="chip border-border bg-panel-2 text-fg-subtle h-4">{t.kind}</span>
                      </div>
                      <p className="text-[13px] leading-5 mt-0.5">{t.text}</p>
                    </div>
                  </div>
                )
              })}
              </div>
            </section>
          )}

          {tab === 'alerts' && (
            <section className="card p-5">
              <CardTitle title="Alerts" sub={`${linkedAlerts.length} linked to this case`} />
              <div className="flex justify-end mb-3">
                {showLink ? (
                  <div className="flex gap-1.5">
                    <select className="input h-7 w-52 text-[12px]" value={linkSelect} onChange={(e) => setLinkSelect(e.target.value)}>
                      <option value="">Choose alert…</option>
                      {(alertChoices?.items ?? []).filter((a) => !incident.alertIds.includes(a.id)).slice(0, 20).map((a) => (
                        <option key={a.id} value={a.id}>{a.title.slice(0, 44)}</option>
                      ))}
                    </select>
                    <button className="btn btn-xs btn-primary" disabled={!linkSelect || linkMut.isPending}
                      onClick={() => linkMut.mutate()}>Link</button>
                    <button className="btn btn-xs btn-ghost" onClick={() => setShowLink(false)}>Cancel</button>
                  </div>
                ) : (
                  <button className="btn btn-xs btn-secondary" onClick={() => setShowLink(true)}><Link2 size={11} /> Link alert</button>
                )}
              </div>
              <div className="divide-y divide-border/60">
                {linkedAlerts.map((a) => (
                  <div key={a.id} className="py-2.5 flex items-center gap-3">
                    <SevBadge sev={a.severity} size="sm" />
                    <div className="min-w-0 flex-1">
                      <div className="text-[12.5px] font-medium truncate">{a.title}</div>
                      <div className="id-mono text-fg-subtle">{a.id.slice(0, 8)}… · {a.source} · {fmtRel(a.receivedAt)}</div>
                    </div>
                    <span className="text-[11px] text-fg-subtle tabnum">{a.indicators.length} IOCs</span>
                  </div>
                ))}
              </div>
              {linkedAlerts.length === 0 && <EmptyState title="No alerts linked" body="Link alerts to group related signals into this investigation." />}
            </section>
          )}

          {tab === 'tasks' && (
            <section className="card p-5">
              <CardTitle title="Tasks" sub={`${incident.tasks.filter((t) => !t.done).length} of ${incident.tasks.length} open`} />
              <div className="flex gap-2 mb-4">
                <input className="input flex-1" placeholder="New task…" value={taskDraft} onChange={(e) => setTaskDraft(e.target.value)}
                  onKeyDown={(e) => { if (e.key === 'Enter' && taskDraft.trim()) taskMut.mutate() }} />
                <select className="input w-32" value={taskAssignee} onChange={(e) => setTaskAssignee(e.target.value)}>
                  <option value="">unassigned</option>
                  {analysts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
                </select>
                <button className="btn btn-primary" disabled={!taskDraft.trim() || taskMut.isPending}
                  onClick={() => taskMut.mutate()}>
                  <Plus size={14} /> Add
                </button>
              </div>
              <div className="divide-y divide-border/60">
                {incident.tasks.map((t) => (
                  <div key={t.id} className="py-2.5 flex items-center gap-3">
                    <input type="checkbox" checked={t.done} onChange={(e) => taskToggleMut.mutate({ taskId: t.id, done: e.target.checked })}
                      className="accent-[var(--accent)] w-3.5 h-3.5 cursor-pointer" aria-label={t.title} />
                    <span className={cn('text-[13px] flex-1', t.done && 'line-through text-fg-subtle')}>{t.title}</span>
                    <Avatar name={t.assignee} size={20} />
                    <span className="text-[11px] text-fg-subtle">{t.due ? (t.due < Date.now() && !t.done ? <span style={{ color: toneFg('critical') }}>overdue</span> : `due ${fmtRel(t.due)}`) : ''}</span>
                  </div>
                ))}
              </div>
              {incident.tasks.length === 0 && <EmptyState title="No tasks yet" />}
            </section>
          )}

          {tab === 'evidence' && (
            <section className="card p-5">
              <CardTitle title="Evidence" sub={`${incident.evidence.length} items`} right={
                <button className="btn btn-xs btn-secondary" disabled={evidenceMut.isPending} onClick={() => evidenceMut.mutate()}>
                  <Paperclip size={12} /> Attach evidence
                </button>
              } />
              <div className="divide-y divide-border/60">
                {incident.evidence.map((ev) => (
                  <div key={ev.id} className="py-2.5">
                    <div className="flex items-center gap-2.5">
                      <Paperclip size={14} className="text-fg-subtle" />
                      <span className="text-[12.5px] font-medium flex-1">{ev.name}</span>
                      <span className="text-[10.5px] text-fg-subtle font-mono">{ev.size} · {fmtDateTime(ev.capturedAt)}</span>
                    </div>
                    {ev.preview && <pre className="font-mono text-[10.5px] leading-4 bg-panel-2 border border-border rounded p-2 mt-2 overflow-x-auto whitespace-pre-wrap">{prettyJson(ev.preview)}</pre>}
                  </div>
                ))}
              </div>
              {incident.evidence.length === 0 && <EmptyState title="No evidence attached" />}
            </section>
          )}

          {tab === 'notes' && (
            <section className="card p-5">
              <CardTitle title="Notes" sub={`${incident.notes.length} entries`} />
              <textarea className="input" rows={3} placeholder="Add an analyst note - timestamped and audit-logged…" value={noteDraft} onChange={(e) => setNoteDraft(e.target.value)} />
              <div className="flex justify-end mt-2">
                <button className="btn btn-primary btn-xs" disabled={!noteDraft.trim() || noteMut.isPending}
                  onClick={() => noteMut.mutate()}>
                  <StickyNote size={12} /> Add note
                </button>
              </div>
              <div className="divide-y divide-border/60 mt-4">
                {incident.notes.map((n) => (
                  <div key={n.id} className="py-3">
                    <div className="flex items-center gap-2 text-[11px] text-fg-subtle mb-1.5">
                      <Avatar name={n.author} size={20} />
                      <span className="font-medium text-fg-muted">{n.author}</span>
                      <span className="font-mono">{fmtDateTime(n.ts)}</span>
                    </div>
                    <p className="text-[13px] leading-5">{n.body}</p>
                  </div>
                ))}
              </div>
              {incident.notes.length === 0 && <EmptyState title="No notes yet" />}
            </section>
          )}
        </div>
      </div>

      {/* Report modal - real markdown from GET /incidents/{id}/report */}
      <Modal open={reportOpen} onClose={() => setReportOpen(false)} title={`Investigation report - ${incident.ref}`} width={680}>
        <p className="text-[12px] text-fg-subtle mb-3">Assembled server-side from the audit-backed timeline, linked alerts, tasks and notes.</p>
        <div className="rounded-md border border-border bg-panel-2 p-3 max-h-[340px] overflow-y-auto">
          <pre className="font-mono text-[11px] leading-4 whitespace-pre-wrap">{reportMd}</pre>
        </div>
        <div className="flex justify-end gap-2 mt-3">
          <button className="btn btn-secondary" onClick={() => { download(`${incident.ref}-report.md`, reportMd, 'text/markdown'); toast('Report downloaded as Markdown') }}>
            <Download size={13} /> Download .md
          </button>
          <button className="btn btn-primary" onClick={() => { setReportOpen(false); toast('Report distribution arrives with the Phase 5 notification service', 'info') }}>
            Approve &amp; distribute
          </button>
        </div>
      </Modal>

      {incident.status === 'closed' && (
        <div className="px-5 pb-4">
          <div className="rounded-md px-3 py-2 text-[12px] flex items-center gap-2"
            style={{ background: 'var(--sev-success-bg)', color: 'var(--sev-success-fg)', border: '1px solid var(--sev-success-border)' }}>
            <CircleCheck size={14} /> Case closed - every change above is preserved in the immutable audit chain.
          </div>
        </div>
      )}
      <div className="px-5 pb-4">
        <div className="rounded-md border border-border bg-panel-2 px-3 py-2 text-[12px] text-fg-muted flex items-center gap-2">
          <CircleAlert size={14} style={{ color: 'var(--sev-warning-fg)' }} />
          Every mutation on this page wrote a timeline entry and an audit-log record - check Settings → Audit log.
        </div>
      </div>
    </div>
  )
}
