// ---- Shared domain types for the mockup ------------------------------------
// In production these come from the Go API's OpenAPI schema. The mock layer
// mirrors that contract 1:1 so the data layer can be swapped out later.

export type Severity = 'critical' | 'high' | 'medium' | 'low' | 'info'
export type AlertStatus = 'new' | 'assigned' | 'escalated' | 'closed' | 'duplicate'
export type SourceType = 'siem' | 'edr' | 'tip' | 'webhook' | 'manual' | 'import'

export interface Indicator {
  id: string
  type: 'ip' | 'domain' | 'url' | 'hash_sha256' | 'email' | 'user'
  value: string
  confidence: number
  tlp: 'clear' | 'green' | 'amber' | 'red'
  enrichment?: { source: string; score?: number; verdict: string; detail?: string }
}

export interface EvidenceItem {
  id: string
  kind: 'raw' | 'file' | 'log_excerpt' | 'screenshot'
  name: string
  size?: string
  capturedAt: number
  preview?: string
}

export interface Alert {
  id: string
  dedupKey: string
  title: string
  description: string
  severity: Severity
  confidence: number
  category: string
  source: string
  sourceType: SourceType
  sourceRef: string
  receivedAt: number
  sourceTs: number
  asset: { hostname?: string; ip?: string; os?: string; owner?: string }
  indicators: Indicator[]
  evidence: EvidenceItem[]
  correlationId?: string
  status: AlertStatus
  assignee?: string
  labels: string[]
}

export type IncidentStatus =
  | 'new' | 'triage' | 'investigating' | 'contained' | 'eradicated' | 'recovered' | 'closed'

export interface TimelineEntry {
  id: string
  ts: number
  kind: 'auto' | 'note' | 'status' | 'task' | 'evidence' | 'approval'
  actor: string
  text: string
}

export interface IncidentNote { id: string; ts: number; author: string; body: string }

export interface IncidentTask {
  id: string
  title: string
  assignee: string
  due?: number
  done: boolean
}

export interface Incident {
  id: string
  ref: string
  title: string
  severity: Severity
  priority: 'P1' | 'P2' | 'P3' | 'P4'
  status: IncidentStatus
  assignee: string
  tags: string[]
  alertIds: string[]
  timeline: TimelineEntry[]
  notes: IncidentNote[]
  tasks: IncidentTask[]
  evidence: EvidenceItem[]
  relatedIds: string[]
  createdAt: number
  updatedAt: number
  slaDue?: number
}

export interface PlaybookStats {
  runs: number
  successRate: number
  avgMs: number
  lastRun?: number
}

export interface Playbook {
  id: string
  name: string
  description: string
  category: string
  version: number
  versionCount: number
  enabled: boolean
  isTemplate: boolean
  hasGraph: boolean
  estimatedMinutes: number
  stats: PlaybookStats
}

export type ExecStatus =
  | 'queued' | 'running' | 'waiting_approval' | 'completed' | 'failed' | 'cancelled' | 'timed_out'

export type NodeRunStatus =
  | 'pending' | 'running' | 'succeeded' | 'failed' | 'skipped' | 'timed_out' | 'cancelled' | 'waiting_approval'

export interface NodeRun {
  id: string
  nodeId: string
  label: string
  kind: string
  status: NodeRunStatus
  startedAt: number
  durMs: number
  attempt: number
  logs: string[]
  error?: string
}

export interface Execution {
  id: string
  playbookId: string
  playbookName: string
  version: number
  trigger: 'webhook' | 'manual' | 'schedule' | 'alert' | 'approval_resume'
  triggerRef?: string
  alertId?: string
  status: ExecStatus
  startedAt: number
  endedAt?: number
  durMs?: number
  nodeRuns: NodeRun[]
  sim?: boolean
}

export interface Integration {
  id: string
  name: string
  category: 'siem' | 'edr' | 'tip' | 'notify' | 'ticketing' | 'other'
  status: 'healthy' | 'degraded' | 'disabled' | 'error'
  enabled: boolean
  latencyMs: number
  callsToday: number
  rateLimitUsed: number
  lastCheck: number
  description: string
  authType: 'api_key' | 'oauth' | 'hmac' | 'basic' | 'none'
  fixtures: boolean
  allowedDomains: string[]
}

export interface Credential {
  id: string
  name: string
  integrationId: string
  type: 'api_key' | 'oauth2' | 'hmac_secret' | 'basic'
  masked: string
  secret: string
  createdAt: number
  lastRotated: number
  lastUsed?: number
}

export interface Approval {
  id: string
  action: string
  detail: string
  severity: Severity
  requestedBy: string
  playbookName: string
  executionId?: string
  alertRef?: string
  createdAt: number
  expiresAt: number
  state: 'pending' | 'approved' | 'rejected' | 'expired'
  decidedBy?: string
  decidedAt?: number
  comment?: string
}

export interface NotificationItem {
  id: string
  ts: number
  title: string
  body: string
  read: boolean
  kind: 'approval' | 'execution' | 'incident' | 'system'
}

export interface AuditEntry {
  id: string
  ts: number
  actor: string
  action: string
  target: string
  ip: string
}

export interface AppUser {
  id: string
  name: string
  email: string
  role: 'admin' | 'analyst' | 'approver' | 'viewer'
  active: boolean
  lastActive: number
}

export type NodeCategory =
  | 'trigger' | 'collection' | 'intel' | 'condition' | 'transform'
  | 'incident' | 'notify' | 'approval' | 'response' | 'utility'
