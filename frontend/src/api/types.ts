// API response types + mappers. The mappers normalize the backend JSON into
// the shared frontend domain types (src/mock/types.ts) — notably converting
// ISO timestamps to epoch ms so all formatters keep working unchanged.
import type {
  Alert, AlertStatus, EvidenceItem, Indicator, Incident, IncidentNote,
  IncidentStatus, IncidentTask, Severity, SourceType, TimelineEntry, AppUser,
} from '../mock/types'

export interface Paged<T> { items: T[]; total: number }

// ---- raw backend shapes (subset we consume) ----

interface RawAlert {
  id: string
  dedupKey: string
  title: string
  description: string
  severity: Severity
  confidence: number
  category: string
  sourceType: SourceType
  source: string
  sourceRef: string
  receivedAt: string
  sourceTs: string | null
  asset: { hostname?: string; ip?: string; os?: string; owner?: string }
  correlationId: string | null
  status: AlertStatus
  assignee: string
  labels: string[]
  duplicateCount: number
  indicators: Array<{ id: string; type: Indicator['type']; value: string; confidence: number; tlp: string }>
}

interface RawAlertDetail extends RawAlert {
  evidence: Array<{ id: string; kind: string; name: string; size: string; capturedAt: string; preview?: string }>
  rawEvent: string | null
}

interface RawIncidentSummary {
  id: string
  ref: string
  title: string
  severity: Severity
  priority: string
  status: IncidentStatus
  assignee: string
  createdAt: string
  updatedAt: string
  alertCount: number
  openTasks: number
}

interface RawIncidentDetail extends RawIncidentSummary {
  alertIds: string[]
  alerts: RawAlert[]
  notes: Array<{ id: string; author: string; authorId: string; body: string; ts: string }>
  tasks: Array<{ id: string; title: string; assignee: string; due: string | null; done: boolean; createdAt: string }>
  evidence: Array<{ id: string; name: string; kind: string; size: string; preview?: string; uploadedBy: string; capturedAt: string }>
  timeline: Array<{ id: string; ts: string; kind: string; actor: string; text: string }>
}

export interface IncidentListItem {
  id: string
  ref: string
  title: string
  severity: Severity
  priority: string
  status: IncidentStatus
  assignee: string
  createdAt: number
  updatedAt: number
  alertCount: number
  openTasks: number
}

export interface IncidentDetail extends Incident {
  alerts: Alert[]
}

// ---- mappers ----

export function mapAlert(a: RawAlert): Alert {
  return {
    id: a.id,
    dedupKey: a.dedupKey,
    title: a.title,
    description: a.description,
    severity: a.severity,
    confidence: a.confidence,
    category: a.category,
    source: a.source,
    sourceType: a.sourceType,
    sourceRef: a.sourceRef,
    receivedAt: Date.parse(a.receivedAt),
    sourceTs: a.sourceTs ? Date.parse(a.sourceTs) : Date.parse(a.receivedAt),
    asset: {
      hostname: a.asset.hostname,
      ip: a.asset.ip,
      os: a.asset.os,
      owner: a.asset.owner,
    },
    indicators: (a.indicators ?? []).map((i) => ({
      id: i.id, type: i.type, value: i.value, confidence: i.confidence,
      tlp: (i.tlp as Indicator['tlp']) ?? 'amber',
    })),
    evidence: [],
    correlationId: a.correlationId ?? undefined,
    status: a.status,
    assignee: a.assignee && a.assignee !== 'unassigned' ? a.assignee : undefined,
    labels: a.labels ?? [],
  }
}

function mapEvidence(e: RawAlertDetail['evidence'][number]): EvidenceItem {
  return {
    id: e.id,
    kind: (e.kind as EvidenceItem['kind']) ?? 'raw',
    name: e.name,
    size: e.size,
    capturedAt: Date.parse(e.capturedAt),
    preview: e.preview,
  }
}

export function mapAlertDetail(raw: RawAlertDetail): Alert {
  const alert = mapAlert(raw)
  alert.evidence = (raw.evidence ?? []).map(mapEvidence)
  return alert
}

export function mapIncidentListItem(raw: RawIncidentSummary): IncidentListItem {
  return {
    id: raw.id, ref: raw.ref, title: raw.title, severity: raw.severity,
    priority: raw.priority, status: raw.status, assignee: raw.assignee,
    createdAt: Date.parse(raw.createdAt), updatedAt: Date.parse(raw.updatedAt),
    alertCount: raw.alertCount, openTasks: raw.openTasks,
  }
}

export function mapIncidentDetail(raw: RawIncidentDetail): IncidentDetail {
  const notes: IncidentNote[] = (raw.notes ?? []).map((n) => ({
    id: n.id, author: n.author, body: n.body, ts: Date.parse(n.ts),
  }))
  const tasks: IncidentTask[] = (raw.tasks ?? []).map((t) => ({
    id: t.id, title: t.title, assignee: t.assignee,
    due: t.due ? Date.parse(t.due) : undefined, done: t.done,
  }))
  const evidence: EvidenceItem[] = (raw.evidence ?? []).map((e) => ({
    id: e.id, kind: (e.kind as EvidenceItem['kind']) ?? 'file', name: e.name,
    size: e.size, capturedAt: Date.parse(e.capturedAt), preview: e.preview,
  }))
  const timeline: TimelineEntry[] = (raw.timeline ?? []).map((t) => ({
    id: t.id, ts: Date.parse(t.ts), kind: (t.kind as TimelineEntry['kind']) ?? 'auto',
    actor: t.actor, text: t.text,
  }))
  const base: Incident = {
    id: raw.id, ref: raw.ref, title: raw.title, severity: raw.severity,
    priority: (raw.priority as Incident['priority']) ?? 'P3',
    status: raw.status,
    assignee: raw.assignee, tags: [], alertIds: raw.alertIds ?? [],
    timeline, notes, tasks, evidence, relatedIds: [],
    createdAt: Date.parse(raw.createdAt), updatedAt: Date.parse(raw.updatedAt),
  }
  return { ...base, alerts: (raw.alerts ?? []).map(mapAlert) }
}

export function mapUser(raw: { id: string; name: string; email: string; role: string }): AppUser {
  return {
    id: raw.id, name: raw.name, email: raw.email,
    role: (raw.role as AppUser['role']) ?? 'viewer',
    active: true, lastActive: Date.now(),
  }
}

export type { RawAlert, RawAlertDetail, RawIncidentSummary, RawIncidentDetail }
