import { create } from 'zustand'
import { NOW, uid, sleep } from '../lib/utils'
import { useUi } from './ui'
import { ALERTS } from '../mock/alerts'
import { INCIDENTS } from '../mock/incidents'
import { PLAYBOOKS, PLAYBOOK_BY_ID, EXECUTIONS } from '../mock/executions'
import { INTEGRATIONS, CREDENTIALS, APPROVALS, APPROVAL_HISTORY, AUDIT, SCHEDULED_JOBS } from '../mock/data'
import { NODE_SETS } from '../mock/nodesets'
import type {
  Alert, Incident, Execution, NodeRun, Approval, Credential, Playbook,
  NodeRunStatus, IncidentStatus, Integration,
} from '../mock/types'

interface DataState {
  alerts: Alert[]
  incidents: Incident[]
  playbooks: Playbook[]
  executions: Execution[]
  approvals: Approval[]
  approvalHistory: Approval[]
  credentials: Credential[]
  integrations: Integration[]
  audit: typeof AUDIT
  jobs: typeof SCHEDULED_JOBS

  assignAlert: (id: string, analyst: string) => void
  setAlertStatus: (id: string, status: Alert['status']) => void
  createIncidentFromAlert: (alertId: string) => Incident
  linkAlertToIncident: (incidentId: string, alertId: string) => void

  createIncident: (p: Partial<Incident>) => Incident
  setIncidentStatus: (id: string, status: IncidentStatus) => void
  assignIncident: (id: string, analyst: string) => void
  addIncidentNote: (id: string, body: string, author: string) => void
  addIncidentTask: (id: string, title: string, assignee: string) => void
  toggleIncidentTask: (incidentId: string, taskId: string) => void
  addIncidentEvidence: (id: string, name: string, actor: string) => void

  togglePlaybook: (id: string) => void
  runPlaybook: (playbookId: string, alertId?: string) => Execution

  cancelExecution: (id: string) => void
  retryNode: (execId: string, nodeId: string) => void
  advanceExecution: (id: string) => void

  decideApproval: (id: string, decision: 'approved' | 'rejected', comment: string, actor: string) => void

  toggleIntegration: (id: string) => void
  testIntegration: (id: string) => Promise<'healthy' | 'error'>

  rotateCredential: (id: string) => void
  addCredential: (c: Omit<Credential, 'id' | 'createdAt' | 'lastRotated' | 'masked'>) => void

  auditLog: (actor: string, action: string, target: string) => void
}

let execCounter = 114
let incidentCounter = 142

const actor = () => useUi.getState().session?.name ?? 'system'
const toast = (msg: string, kind: 'success' | 'error' | 'info' = 'success') => useUi.getState().toast(msg, kind)
const notify = (n: { title: string; body: string; kind: 'approval' | 'execution' | 'incident' | 'system' }) =>
  useUi.getState().pushNotification(n)

export const useData = create<DataState>()((set, get) => ({
  alerts: ALERTS,
  incidents: INCIDENTS,
  playbooks: PLAYBOOKS,
  executions: EXECUTIONS,
  approvals: APPROVALS,
  approvalHistory: APPROVAL_HISTORY,
  credentials: CREDENTIALS,
  integrations: INTEGRATIONS,
  audit: AUDIT,
  jobs: SCHEDULED_JOBS,

  auditLog: (a, action, target) => set((s) => ({
    audit: [{ id: uid('aud'), ts: NOW, actor: a, action, target, ip: '10.4.1.35' }, ...s.audit],
  })),

  // ---- Alerts ----------------------------------------------------------

  assignAlert: (id, analyst) => {
    set((s) => ({ alerts: s.alerts.map((a) => (a.id === id ? { ...a, assignee: analyst, status: a.status === 'new' ? 'assigned' : a.status } : a)) }))
    get().auditLog(actor(), 'alert.assign', `${id} → ${analyst}`)
    toast(`${id} assigned to ${analyst}`)
  },

  setAlertStatus: (id, status) => {
    set((s) => ({ alerts: s.alerts.map((a) => (a.id === id ? { ...a, status } : a)) }))
    get().auditLog(actor(), 'alert.status', `${id} → ${status}`)
  },

  createIncidentFromAlert: (alertId) => {
    const alert = get().alerts.find((a) => a.id === alertId)
    incidentCounter += 1
    const inc: Incident = {
      id: `inc-${incidentCounter}`,
      ref: `INC-2026-${String(incidentCounter).padStart(4, '0')}`,
      title: alert ? alert.title : 'New incident',
      severity: alert?.severity ?? 'medium',
      priority: alert?.severity === 'critical' ? 'P1' : 'P2',
      status: 'new',
      assignee: 'unassigned',
      tags: ['auto-created'],
      alertIds: [alertId],
      timeline: [{ id: uid('tl'), ts: NOW, kind: 'auto', actor: 'Manual action', text: `Incident created from alert ${alertId}.` }],
      notes: [], tasks: [], evidence: [], relatedIds: [],
      createdAt: NOW, updatedAt: NOW,
    }
    set((s) => ({ incidents: [inc, ...s.incidents] }))
    if (alert) set((s) => ({ alerts: s.alerts.map((a) => (a.id === alertId ? { ...a, status: 'escalated' } : a)) }))
    get().auditLog(actor(), 'incident.create', inc.ref)
    toast(`Incident ${inc.ref} created from ${alertId}`)
    return inc
  },

  linkAlertToIncident: (incidentId, alertId) => {
    set((s) => ({
      incidents: s.incidents.map((i) => (i.id === incidentId
        ? { ...i, alertIds: [...new Set([...i.alertIds, alertId])], updatedAt: NOW,
            timeline: [...i.timeline, { id: uid('tl'), ts: NOW, kind: 'auto' as const, actor: 'Manual action', text: `Alert ${alertId} linked to case.` }] }
        : i)),
    }))
    get().auditLog(actor(), 'incident.link_alert', `${alertId} → ${incidentId}`)
    toast(`Alert ${alertId} linked to case`)
  },

  // ---- Incidents ---------------------------------------------------------

  createIncident: (p) => {
    incidentCounter += 1
    const inc: Incident = {
      id: `inc-${incidentCounter}`,
      ref: `INC-2026-${String(incidentCounter).padStart(4, '0')}`,
      title: p.title ?? 'Untitled incident',
      severity: p.severity ?? 'medium',
      priority: p.priority ?? 'P3',
      status: 'new',
      assignee: p.assignee ?? 'unassigned',
      tags: p.tags ?? [],
      alertIds: p.alertIds ?? [],
      timeline: [{ id: uid('tl'), ts: NOW, kind: 'auto', actor: 'Manual action', text: 'Incident created.' }],
      notes: [], tasks: [], evidence: [], relatedIds: [],
      createdAt: NOW, updatedAt: NOW,
    }
    set((s) => ({ incidents: [inc, ...s.incidents] }))
    get().auditLog(actor(), 'incident.create', inc.ref)
    return inc
  },

  setIncidentStatus: (id, status) => {
    set((s) => ({
      incidents: s.incidents.map((i) => (i.id === id
        ? { ...i, status, updatedAt: NOW, timeline: [...i.timeline, { id: uid('tl'), ts: NOW, kind: 'status' as const, actor: actor(), text: `Status changed to ${status}.` }] }
        : i)),
    }))
    get().auditLog(actor(), 'incident.status', `${id} → ${status}`)
  },

  assignIncident: (id, analyst) => {
    set((s) => ({ incidents: s.incidents.map((i) => (i.id === id ? { ...i, assignee: analyst, updatedAt: NOW } : i)) }))
    get().auditLog(actor(), 'incident.assign', `${id} → ${analyst}`)
  },

  addIncidentNote: (id, body, author) => {
    set((s) => ({
      incidents: s.incidents.map((i) => (i.id === id
        ? { ...i, updatedAt: NOW,
            notes: [{ id: uid('note'), ts: NOW, author, body }, ...i.notes],
            timeline: [...i.timeline, { id: uid('tl'), ts: NOW, kind: 'note' as const, actor: author, text: body.length > 90 ? body.slice(0, 87) + '…' : body }] }
        : i)),
    }))
    get().auditLog(actor(), 'incident.note', id)
  },

  addIncidentTask: (id, title, assignee) => {
    set((s) => ({
      incidents: s.incidents.map((i) => (i.id === id
        ? { ...i, updatedAt: NOW,
            tasks: [...i.tasks, { id: uid('tsk'), title, assignee, done: false, due: NOW + 3 * 3_600_000 }],
            timeline: [...i.timeline, { id: uid('tl'), ts: NOW, kind: 'task' as const, actor: actor(), text: `Task assigned to ${assignee}: ${title}` }] }
        : i)),
    }))
    get().auditLog(actor(), 'incident.task', id)
  },

  toggleIncidentTask: (incidentId, taskId) => {
    set((s) => ({
      incidents: s.incidents.map((i) => (i.id === incidentId
        ? { ...i, tasks: i.tasks.map((t) => (t.id === taskId ? { ...t, done: !t.done } : t)) }
        : i)),
    }))
  },

  addIncidentEvidence: (id, name, who) => {
    set((s) => ({
      incidents: s.incidents.map((i) => (i.id === id
        ? { ...i, updatedAt: NOW,
            evidence: [...i.evidence, { id: uid('ev'), kind: 'file' as const, name, size: '412 KB', capturedAt: NOW }],
            timeline: [...i.timeline, { id: uid('tl'), ts: NOW, kind: 'evidence' as const, actor: who, text: `Evidence attached: ${name}` }] }
        : i)),
    }))
    get().auditLog(actor(), 'incident.evidence', `${id}: ${name}`)
    toast(`Evidence "${name}" attached`)
  },

  // ---- Playbooks & executions -------------------------------------------

  togglePlaybook: (id) => {
    set((s) => ({ playbooks: s.playbooks.map((p) => (p.id === id ? { ...p, enabled: !p.enabled } : p)) }))
    const pb = get().playbooks.find((p) => p.id === id)
    get().auditLog(actor(), 'playbook.toggle', `${pb?.name} → ${pb?.enabled ? 'enabled' : 'disabled'}`)
  },

  runPlaybook: (playbookId, alertId) => {
    const pb = PLAYBOOK_BY_ID[playbookId]
    execCounter += 1
    const nodeSet = NODE_SETS[playbookId] ?? NODE_SETS.default
    const exec: Execution = {
      id: `exe-${String(execCounter).padStart(4, '0')}`,
      playbookId, playbookName: pb?.name ?? 'Unknown playbook',
      version: pb?.version ?? 1,
      trigger: alertId ? 'alert' : 'manual',
      triggerRef: alertId,
      alertId,
      status: 'running',
      startedAt: NOW,
      nodeRuns: nodeSet.map(([kind, label, cat], i): NodeRun => ({
        id: `nr-${execCounter}-${i}`, nodeId: `${kind}-${i}`, label, kind: cat,
        status: i === 0 ? 'running' : 'pending', startedAt: NOW, durMs: 0, attempt: 1,
        logs: [`[${new Date(NOW).toISOString()}] execution started — queued node "${label}"`],
      })),
    }
    set((s) => ({ executions: [exec, ...s.executions] }))
    get().auditLog(actor(), 'execution.start', `${exec.id} (${exec.playbookName})`)
    notify({ title: 'Execution started', body: `${exec.playbookName} — ${exec.id}`, kind: 'execution' })
    void get().advanceExecution(exec.id)
    return exec
  },

  advanceExecution: (id) => {
    void (async () => {
      for (let i = 0; i < 40; i++) {
        await sleep(700 + Math.random() * 500)
        const exec = get().executions.find((e) => e.id === id)
        if (!exec || exec.status !== 'running') return
        const idx = exec.nodeRuns.findIndex((n) => n.status === 'running' || n.status === 'pending')
        if (idx === -1) {
          const endedAt = Date.now()
          set((s) => ({ executions: s.executions.map((e) => (e.id === id ? { ...e, status: 'completed', endedAt, durMs: endedAt - e.startedAt } : e)) }))
          toast(`${exec.playbookName} completed`)
          return
        }
        const target = exec.nodeRuns[idx]
        const isApproval = target.kind === 'approval'
        set((s) => ({
          executions: s.executions.map((e) => (e.id === id
            ? { ...e, nodeRuns: e.nodeRuns.map((n, j) => {
                if (j < idx) return n.status === 'pending' || n.status === 'running' ? { ...n, status: 'succeeded' as NodeRunStatus, durMs: n.durMs || 800 } : n
                if (j === idx) return { ...n, status: (isApproval ? 'waiting_approval' : 'succeeded') as NodeRunStatus, durMs: n.durMs || 900,
                  logs: [...n.logs, `[${new Date().toISOString()}] node "${n.label}" ${isApproval ? 'paused — approval required' : 'completed'}`] }
                return n
              }) }
            : e)),
        }))
        if (isApproval) {
          const approval: Approval = {
            id: uid('apr'), action: `Approve continuation of ${exec.playbookName}`,
            detail: `Execution ${exec.id} paused at "${target.label}". Review the action before the run continues.`,
            severity: 'high', requestedBy: exec.playbookName, playbookName: exec.playbookName,
            executionId: exec.id, alertRef: exec.alertId,
            createdAt: Date.now(), expiresAt: Date.now() + 4 * 3_600_000, state: 'pending',
          }
          set((s) => ({ approvals: [approval, ...s.approvals] }))
          notify({ title: 'Approval required', body: `${approval.action} — expires in 4h`, kind: 'approval' })
          return
        }
      }
    })()
  },

  cancelExecution: (id) => {
    set((s) => ({ executions: s.executions.map((e) => (e.id === id ? { ...e, status: 'cancelled', endedAt: NOW, durMs: NOW - e.startedAt, nodeRuns: e.nodeRuns.map((n) => (n.status === 'running' || n.status === 'pending' ? { ...n, status: 'cancelled' as NodeRunStatus } : n)) } : e)) }))
    get().auditLog(actor(), 'execution.cancel', id)
    toast(`Execution ${id} cancelled`, 'info')
  },

  retryNode: (execId, nodeId) => {
    void (async () => {
      set((s) => ({ executions: s.executions.map((e) => (e.id === execId ? { ...e, status: 'running', endedAt: undefined, nodeRuns: e.nodeRuns.map((n) => (n.id === nodeId ? { ...n, status: 'running' as NodeRunStatus, attempt: n.attempt + 1, logs: [...n.logs, `[${new Date().toISOString()}] retry attempt ${n.attempt + 1} (backoff 2s, jitter on)`] } : n)) } : e)) }))
      await sleep(1600)
      set((s) => ({ executions: s.executions.map((e) => (e.id === execId
        ? { ...e, status: 'completed', endedAt: Date.now(), durMs: Date.now() - e.startedAt, nodeRuns: e.nodeRuns.map((n) => (n.id === nodeId
            ? { ...n, status: 'succeeded' as NodeRunStatus, logs: [...n.logs, `[${new Date().toISOString()}] retry succeeded (200 OK)`] }
            : (n.status === 'pending' ? { ...n, status: 'succeeded' as NodeRunStatus, durMs: 600 } : n))) }
        : e)) }))
      const e = get().executions.find((x) => x.id === execId)
      toast(`Node retried successfully — ${e?.playbookName} completed`)
    })()
  },

  // ---- Approvals ----------------------------------------------------------

  decideApproval: (id, decision, comment, who) => {
    const apr = get().approvals.find((a) => a.id === id)
    if (!apr) return
    set((s) => ({ approvals: s.approvals.filter((a) => a.id !== id), approvalHistory: [{ ...apr, state: decision, decidedBy: who, decidedAt: Date.now(), comment }, ...s.approvalHistory] }))
    get().auditLog(who, decision === 'approved' ? 'approval.grant' : 'approval.reject', apr.action)
    notify({ title: decision === 'approved' ? 'Approval granted' : 'Approval rejected', body: `${who}: ${apr.action}`, kind: 'approval' })
    toast(decision === 'approved' ? `Approved: ${apr.action}` : `Rejected: ${apr.action}`, decision === 'approved' ? 'success' : 'info')
    if (apr.executionId) {
      const exec = get().executions.find((e) => e.id === apr.executionId)
      if (exec && decision === 'approved') {
        void (async () => {
          set((s) => ({ executions: s.executions.map((e) => (e.id === apr.executionId ? { ...e, status: 'running', nodeRuns: e.nodeRuns.map((n) => (n.status === 'waiting_approval' ? { ...n, status: 'succeeded' as NodeRunStatus, logs: [...n.logs, `[${new Date().toISOString()}] approved by ${who} — resuming`] } : n)) } : e)) }))
          await sleep(1500)
          set((s) => ({
            executions: s.executions.map((e) => (e.id === apr.executionId
              ? { ...e, status: 'completed', endedAt: Date.now(), durMs: Date.now() - e.startedAt,
                  nodeRuns: e.nodeRuns.map((n) => (n.status === 'pending' || n.status === 'running' ? { ...n, status: 'succeeded' as NodeRunStatus, durMs: n.durMs || 700, logs: [...n.logs, `[${new Date().toISOString()}] completed after approval`] } : n)) }
              : e)),
          }))
          toast(`${exec.playbookName} resumed and completed`)
        })()
      } else if (exec) {
        set((s) => ({ executions: s.executions.map((e) => (e.id === apr.executionId ? { ...e, status: 'cancelled', endedAt: Date.now(), nodeRuns: e.nodeRuns.map((n) => (n.status === 'waiting_approval' ? { ...n, status: 'cancelled' as NodeRunStatus, logs: [...n.logs, `[${new Date().toISOString()}] rejected by ${who} — execution halted`] } : n)) } : e)) }))
      }
    }
  },

  // ---- Integrations ---------------------------------------------------------

  toggleIntegration: (id) => {
    set((s) => ({ integrations: s.integrations.map((i) => (i.id === id ? { ...i, enabled: !i.enabled, status: i.enabled ? 'disabled' : 'healthy' } : i)) }))
    const integ = get().integrations.find((i) => i.id === id)
    get().auditLog(actor(), 'integration.toggle', `${integ?.name} → ${integ?.enabled ? 'enabled' : 'disabled'}`)
  },

  testIntegration: async (id) => {
    await sleep(900 + Math.random() * 700)
    const ok = id !== 'int-jira'
    set((s) => ({ integrations: s.integrations.map((i) => (i.id === id ? { ...i, status: ok ? 'healthy' : 'error', lastCheck: Date.now() } : i)) }))
    return ok ? 'healthy' : 'error'
  },

  // ---- Credentials -----------------------------------------------------------

  rotateCredential: (id) => {
    void (async () => {
      await sleep(800)
      set((s) => ({ credentials: s.credentials.map((c) => (c.id === id ? { ...c, masked: '••••••••••••' + Math.random().toString(16).slice(2, 6), lastRotated: Date.now() } : c)) }))
      get().auditLog(actor(), 'credential.rotate', id)
      toast('Credential rotated — new envelope key wrapped with master key')
    })()
  },

  addCredential: (c) => {
    const cred: Credential = { ...c, id: uid('cred'), masked: '••••••••••••' + c.secret.slice(-4), createdAt: Date.now(), lastRotated: Date.now() }
    set((s) => ({ credentials: [cred, ...s.credentials] }))
    get().auditLog(actor(), 'credential.create', cred.name)
    toast(`Credential "${cred.name}" stored (envelope-encrypted)`)
  },
}))
