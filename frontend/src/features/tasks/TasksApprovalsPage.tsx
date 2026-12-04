import { useState, type CSSProperties } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import {
  UserCheck, CircleCheck, CircleX, Clock, History, MessageSquare,
} from 'lucide-react'
import { useUi } from '../../stores/ui'
import { useApprovals } from '../../api/hooks'
import { decideApproval } from '../../api/endpoints'
import { SevBadge, Avatar, Tabs, EmptyState, useNow, Modal, PageHeader, toneFg } from '../../components/ui'
import { fmtRel, fmtCountdown, fmtDateTime, cn } from '../../lib/utils'

/** Decision state → semantic chip style (anything unknown/expired falls back to pending). */
const DECISION_CHIP: Record<string, CSSProperties> = {
  approved: { background: 'var(--sev-success-bg)', color: 'var(--sev-success-fg)', border: '1px solid var(--sev-success-border)' },
  rejected: { background: 'var(--sev-critical-bg)', color: 'var(--sev-critical-fg)', border: '1px solid var(--sev-critical-border)' },
}
const DECISION_CHIP_OTHER: CSSProperties = { background: 'var(--sev-pending-bg)', color: 'var(--sev-pending-fg)', border: '1px solid var(--sev-pending-border)' }

export function TasksApprovalsPage() {
  const { session, toast } = useUi()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [tab, setTab] = useState('approvals')
  const [decide, setDecide] = useState<{ id: string; decision: 'approved' | 'rejected' } | null>(null)
  const [comment, setComment] = useState('')
  useNow(20_000)

  const { data: approvals, isLoading } = useApprovals('pending')
  const { data: history } = useApprovals('all', false)
    const role = session?.role ?? 'viewer'
  const canDecide = role === 'admin' || role === 'approver'

  const pending = (approvals?.items ?? []).filter((a) => a.state === 'pending')
  const decided = (history?.items ?? []).filter((a) => a.state !== 'pending')

  const decideMut = useMutation({
    mutationFn: (p: { id: string; decision: string; comment: string }) => decideApproval(p.id, p.decision, p.comment),
    onSuccess: (_r, p) => {
      toast(p.decision === 'approved' ? 'Approved - execution resumed on the engine' : 'Rejected - execution cancelled')
      void queryClient.invalidateQueries({ queryKey: ['approvals'] })
      void queryClient.invalidateQueries({ queryKey: ['executions'] })
      void queryClient.invalidateQueries({ queryKey: ['audit'] })
    },
  })

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Tasks & approvals"
        description="Consequential playbook actions pause here for a human decision. Every approve or reject is written to the immutable audit chain."
        meta={<Tabs active={tab} onChange={setTab} tabs={[
          { id: 'approvals', label: 'Approval requests', count: pending.length },
          { id: 'history', label: 'Decision history', count: decided.length },
        ]} />} />

      <div>
        {tab === 'approvals' && (
          <div className="space-y-3">
            {!canDecide && (
              <div className="rounded-md px-3 py-2 text-[12px]" style={{ background: 'var(--sev-warning-bg)', color: 'var(--sev-warning-fg)', border: '1px solid var(--sev-warning-border)' }}>
                Your role ({role}) can view but not decide approvals - RBAC enforced server-side.
              </div>
            )}
            {isLoading && <span className="text-[12px] text-fg-subtle">Loading approvals...</span>}
            {pending.map((a) => {
              const urgent = Date.parse(a.expiresAt) - Date.now() < 30 * 60_000
              return (
              <div key={a.id} className="card p-4">
                <div className="flex items-start gap-3">
                  <span className="flex items-center justify-center w-8 h-8 rounded-md border shrink-0"
                    style={{ background: 'var(--sev-warning-bg)', color: 'var(--sev-warning-fg)', borderColor: 'var(--sev-warning-border)' }}>
                    <UserCheck size={15} />
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2 flex-wrap">
                      <h3 className="text-[13.5px] font-semibold">{a.action}</h3>
                      <SevBadge sev={a.severity as 'critical' | 'high' | 'medium' | 'low' | 'info'} size="sm" />
                    </div>
                    <p className="text-[12.5px] text-fg-muted leading-5 mt-1">{a.detail}</p>
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 mt-2 text-[11px] text-fg-subtle">
                      <span className="id-mono" title={a.executionId || undefined}>{a.playbookName}{a.executionId ? ` - ${a.executionId.slice(0, 8)}…` : ''}</span>
                      <span>requested {fmtRel(Date.parse(a.requestedAt))}</span>
                      <span className={cn('flex items-center gap-1 tabnum', urgent && 'font-medium')} style={urgent ? { color: toneFg('critical') } : undefined}>
                        <Clock size={12} /> {fmtCountdown(Date.parse(a.expiresAt))}
                      </span>
                    </div>
                  </div>
                  <div className="flex flex-col gap-1.5 shrink-0">
                    <button className="btn btn-xs btn-success" disabled={!canDecide}
                      onClick={() => { setDecide({ id: a.id, decision: 'approved' }); setComment('') }}>
                      <CircleCheck size={12} /> Approve
                    </button>
                    <button className="btn btn-xs btn-danger" disabled={!canDecide}
                      onClick={() => { setDecide({ id: a.id, decision: 'rejected' }); setComment('') }}>
                      <CircleX size={12} /> Reject
                    </button>
                    <button className="btn btn-xs btn-ghost" onClick={() => navigate(a.executionId ? '/executions' : '/incidents')}>Inspect run</button>
                  </div>
                </div>
              </div>
              )
            })}
            {!isLoading && pending.length === 0 && <EmptyState icon={<UserCheck size={20} />} title="No pending approvals" body="Playbooks pause here when a consequential action needs a human decision." />}
          </div>
        )}

        {tab === 'history' && (
          <div className="card">
            <table className="w-full">
              <thead><tr className="border-b border-border">
                <th className="th">Action</th><th className="th">Decision</th><th className="th">By</th><th className="th">When</th><th className="th">Comment</th>
              </tr></thead>
              <tbody>
                {decided.map((h) => (
                  <tr key={h.id} className="border-b border-border/50 last:border-0">
                    <td className="td">
                      <div className="text-[12.5px] font-medium">{h.action}</div>
                      <div className="text-[10.5px] text-fg-subtle font-mono">{h.playbookName} - requested {fmtRel(Date.parse(h.requestedAt))}</div>
                    </td>
                    <td className="td">
                      <span className="chip" style={DECISION_CHIP[h.state] ?? DECISION_CHIP_OTHER}>
                        {h.state}{h.state === 'expired' && ' - escalated'}
                      </span>
                    </td>
                    <td className="td"><div className="flex items-center gap-1.5"><Avatar name={h.decidedBy || 'policy'} size={20} /><span className="text-[12px]">{h.decidedBy || 'policy'}</span></div></td>
                    <td className="td text-[12px] text-fg-subtle">{h.decidedAt ? fmtDateTime(Date.parse(h.decidedAt)) : '-'}</td>
                    <td className="td text-[12px] text-fg-muted max-w-[260px]">{h.comment || <span className="text-fg-subtle">-</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {decided.length === 0 && <EmptyState icon={<History size={20} />} title="No decisions recorded yet" />}
          </div>
        )}

        {tab === 'tasks' && (
          <div className="card p-4 text-[12px] text-fg-subtle">
            Task checklists live inside each incident workspace - open a case from the Incidents page to work its checklist.
          </div>
        )}
      </div>

      <Modal open={!!decide} onClose={() => setDecide(null)}
        title={decide?.decision === 'approved' ? 'Approve action' : 'Reject action'} width={480}>
        <p className="text-[12.5px] text-fg-muted mb-3">
          {decide?.decision === 'approved'
            ? 'The paused execution resumes immediately. Your decision is recorded in the immutable audit chain.'
            : 'The execution is cancelled. The requesting playbook halts on its governance path.'}
        </p>
        <label className="label">Decision comment {decide?.decision === 'rejected' && <span style={{ color: toneFg('critical') }}>*</span>}</label>
        <textarea className="input" rows={3} value={comment} onChange={(e) => setComment(e.target.value)}
          placeholder={decide?.decision === 'approved' ? 'e.g. Confirmed malicious via MISP event 4471' : 'e.g. Too disruptive - schedule maintenance window first'} />
        <div className="flex justify-end gap-2 mt-4">
          <button className="btn btn-secondary" onClick={() => setDecide(null)}>Cancel</button>
          <button className={cn('btn', decide?.decision === 'approved' ? 'btn-success' : 'btn-danger')}
            disabled={decide?.decision === 'rejected' && comment.trim() === ''}
            onClick={() => {
              if (!decide) return
              decideMut.mutate({ id: decide.id, decision: decide.decision, comment: comment.trim() })
              setDecide(null)
            }}>
            <MessageSquare size={13} /> Confirm {decide?.decision === 'approved' ? 'approval' : 'rejection'}
          </button>
        </div>
        <p className="text-[10.5px] text-fg-subtle mt-3 flex items-center gap-1"><History size={12} /> Approval history is immutable - decisions cannot be edited after submission.</p>
      </Modal>
    </div>
  )
}

// useIncidentDetail kept for future drill-down

