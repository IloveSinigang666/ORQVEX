// Endpoint functions. Every function maps raw API JSON onto shared frontend
// domain types via src/api/types.ts mappers.
import { api, setTokens, clearTokens, API_BASE } from './client'
import {
  mapAlert, mapAlertDetail, mapIncidentDetail, mapIncidentListItem, mapUser,
  type IncidentDetail, type IncidentListItem, type Paged,
} from './types'
import type { Alert, AlertStatus, AppUser } from '../mock/types'

// ---- auth ----

export async function login(email: string, password: string): Promise<AppUser> {
  const res = await api<{ accessToken: string; refreshToken: string; user: { id: string; name: string; email: string; role: string } }>(
    '/api/v1/auth/login', { method: 'POST', body: { email, password } })
  setTokens(res.accessToken, res.refreshToken)
  return mapUser(res.user)
}

export async function fetchMe(): Promise<AppUser> {
  const raw = await api<{ id: string; name: string; role: string; email?: string }>('/api/v1/auth/me')
  return mapUser({ id: raw.id, name: raw.name, email: raw.email ?? '', role: raw.role })
}

export async function logout(): Promise<void> {
  const refresh = localStorage.getItem('soar-refresh')
  try {
    if (refresh) await api('/api/v1/auth/logout', { method: 'POST', body: { refreshToken: refresh } })
  } finally {
    clearTokens()
  }
}

// ---- users ----

export async function fetchUsers(): Promise<Array<{ id: string; name: string; email: string; role: string }>> {
  const res = await api<{ items: Array<{ id: string; name: string; email: string; role: string }> }>('/api/v1/users')
  return res.items
}

// ---- webhook sources (ingest) ----

export interface WebhookSource {
  id: string
  name: string
  /** Masked preview only - the raw secret is never returned by the API. */
  secretMasked: string
  enabled: boolean
  createdAt: string
}

export function fetchWebhookSources(): Promise<WebhookSource[]> {
  return api<WebhookSource[] | { items: WebhookSource[] }>('/api/v1/ingest/sources').then((r) =>
    Array.isArray(r) ? r : (r as { items: WebhookSource[] }).items,
  )
}

export function rotateWebhookSource(id: string): Promise<{ name: string; secret: string }> {
  return api<{ name: string; secret: string }>(`/api/v1/ingest/sources/${id}/rotate`, { method: 'POST' })
}

// ---- notifications (OS toast watcher feed) ----

export interface PlatformNotification {
  id: string
  title: string
  body: string
  kind: string
  read: boolean
  createdAt: string
}

export function fetchNotifications(): Promise<PlatformNotification[]> {
  return api<PlatformNotification[] | { items: PlatformNotification[] }>('/api/v1/notifications').then((r) =>
    Array.isArray(r) ? r : (r as { items: PlatformNotification[] }).items,
  )
}

// ---- alerts ----

export interface AlertFilter {
  severity?: string
  status?: string
  source?: string
  q?: string
  limit?: number
}

export async function fetchAlerts(f: AlertFilter = {}): Promise<Paged<Alert>> {
  const params = new URLSearchParams()
  if (f.severity) params.set('severity', f.severity)
  if (f.status) params.set('status', f.status)
  if (f.source) params.set('source', f.source)
  if (f.q) params.set('q', f.q)
  params.set('limit', String(f.limit ?? 100))
  const res = await api<Paged<import('./types').RawAlert>>(`/api/v1/alerts?${params.toString()}`)
  return { items: res.items.map(mapAlert), total: res.total }
}

export async function fetchAlertDetail(id: string): Promise<Alert> {
  return mapAlertDetail(await api<import('./types').RawAlertDetail>(`/api/v1/alerts/${id}`))
}

export async function assignAlert(id: string, assigneeId: string): Promise<void> {
  await api(`/api/v1/alerts/${id}/assign`, { method: 'POST', body: { assigneeId } })
}

export async function setAlertStatus(id: string, status: AlertStatus): Promise<void> {
  await api(`/api/v1/alerts/${id}/status`, { method: 'POST', body: { status } })
}

// ---- incidents ----

export interface IncidentFilter {
  status?: string // 'all' | 'open' | specific status
  q?: string
  limit?: number
}

export async function fetchIncidents(f: IncidentFilter = {}): Promise<Paged<IncidentListItem>> {
  const params = new URLSearchParams()
  if (f.status && f.status !== 'all') params.set('status', f.status)
  if (f.q) params.set('q', f.q)
  params.set('limit', String(f.limit ?? 100))
  const res = await api<Paged<import('./types').RawIncidentSummary>>(`/api/v1/incidents?${params.toString()}`)
  return { items: res.items.map(mapIncidentListItem), total: res.total }
}

export async function fetchIncidentDetail(id: string): Promise<IncidentDetail> {
  return mapIncidentDetail(await api<import('./types').RawIncidentDetail>(`/api/v1/incidents/${id}`))
}

export interface CreateIncidentInput {
  title: string
  severity?: string
  priority?: string
  assigneeId?: string
  alertIds?: string[]
}

export async function createIncident(input: CreateIncidentInput): Promise<IncidentListItem> {
  const raw = await api<import('./types').RawIncidentSummary>('/api/v1/incidents', { method: 'POST', body: input })
  return mapIncidentListItem(raw)
}

export interface UpdateIncidentInput {
  title?: string
  severity?: string
  priority?: string
  status?: string
  assigneeId?: string
}

export async function updateIncident(id: string, patch: UpdateIncidentInput): Promise<void> {
  await api(`/api/v1/incidents/${id}`, { method: 'PATCH', body: patch })
}

export async function addIncidentNote(incidentId: string, body: string): Promise<void> {
  await api(`/api/v1/incidents/${incidentId}/notes`, { method: 'POST', body: { body } })
}

export async function addIncidentTask(incidentId: string, title: string, assigneeId?: string, dueHours?: number): Promise<void> {
  await api(`/api/v1/incidents/${incidentId}/tasks`, {
    method: 'POST',
    body: { title, assigneeId, dueHours },
  })
}

export async function setTaskDone(incidentId: string, taskId: string, done: boolean): Promise<void> {
  await api(`/api/v1/incidents/${incidentId}/tasks/${taskId}`, { method: 'PATCH', body: { done } })
}

export async function addIncidentEvidence(incidentId: string, name: string, content: string, kind = 'file'): Promise<void> {
  await api(`/api/v1/incidents/${incidentId}/evidence`, { method: 'POST', body: { name, kind, content } })
}

export async function linkAlert(incidentId: string, alertId: string): Promise<void> {
  await api(`/api/v1/incidents/${incidentId}/alerts`, { method: 'POST', body: { alertId } })
}

export async function fetchIncidentReport(incidentId: string): Promise<string> {
  return api<string>(`/api/v1/incidents/${incidentId}/report`, { raw: true })
}

// ---- playbooks (Phase 2 engine) ----

export interface PlaybookSummary {
  id: string
  name: string
  description: string
  category: string
  enabled: boolean
  version: number
  versionCount: number
  runs: number
  completed: number
  failed: number
  successRate: number
  avgMs?: number
  lastRun?: number
}

function mapPlaybook(raw: Record<string, unknown>): PlaybookSummary {
  return {
    id: raw.id as string,
    name: raw.name as string,
    description: (raw.description as string) ?? '',
    category: (raw.category as string) ?? 'general',
    enabled: !!raw.enabled,
    version: (raw.version as number) ?? 1,
    versionCount: (raw.versionCount as number) ?? 1,
    runs: (raw.runs as number) ?? 0,
    completed: (raw.completed as number) ?? 0,
    failed: (raw.failed as number) ?? 0,
    successRate: (raw.successRate as number) ?? 0,
    avgMs: raw.avgMs as number | undefined,
    lastRun: raw.lastRun ? Date.parse(raw.lastRun as string) : undefined,
  }
}

export async function fetchPlaybooks(): Promise<Paged<PlaybookSummary>> {
  const res = await api<{ items: Array<Record<string, unknown>> }>('/api/v1/playbooks')
  return { items: res.items.map(mapPlaybook), total: res.items.length }
}

export async function setPlaybookEnabled(id: string, enabled: boolean): Promise<void> {
  await api(`/api/v1/playbooks/${id}`, { method: 'PATCH', body: { enabled } })
}

export async function runPlaybook(playbookId: string, alertId?: string): Promise<string> {
  const res = await api<{ executionId: string }>(`/api/v1/playbooks/${playbookId}/run`, {
    method: 'POST', body: alertId ? { alertId } : {},
  })
  return res.executionId
}

// ---- executions (Phase 2 engine) ----

export interface NodeRunDTO {
  id: string
  nodeKey: string
  nodeType: string
  label: string
  attempt: number
  status: string
  input?: Record<string, unknown>
  output?: Record<string, unknown>
  error?: string
  startedAt?: string
  endedAt?: string
  durationMs?: number
  logs: Array<{ ts: string; msg: string; level: string }>
}

export interface ExecutionDTO {
  id: string
  playbookId: string
  playbookName: string
  version: number
  trigger: string
  triggerRef?: string
  status: string
  startedAt?: string
  endedAt?: string
  durationMs?: number
  error?: string
  alertId?: string
  nodeRuns?: NodeRunDTO[]
  nodesTotal?: number
  nodesSucceeded?: number
  nodesFailed?: number
}

export interface ExecutionFilter {
  status?: string
  playbookId?: string
  limit?: number
}

export async function fetchExecutions(f: ExecutionFilter = {}): Promise<Paged<ExecutionDTO>> {
  const params = new URLSearchParams()
  if (f.status && f.status !== 'all') params.set('status', f.status)
  if (f.playbookId) params.set('playbookId', f.playbookId)
  params.set('limit', String(f.limit ?? 100))
  const res = await api<{ items: ExecutionDTO[]; total: number }>(`/api/v1/executions?${params.toString()}`)
  return {
    items: res.items.map((e) => ({ ...e, startedAt: e.startedAt, endedAt: e.endedAt })),
    total: res.total,
  }
}

export async function fetchExecutionDetail(id: string): Promise<ExecutionDTO> {
  return api<ExecutionDTO>(`/api/v1/executions/${id}`)
}

export async function cancelExecution(id: string): Promise<void> {
  await api(`/api/v1/executions/${id}/cancel`, { method: 'POST', body: {} })
}

export async function retryExecution(id: string): Promise<void> {
  await api(`/api/v1/executions/${id}/retry`, { method: 'POST', body: {} })
}

// ---- node catalog + graph validation (Phase 3 builder) ----

export interface ServerFieldDef {
  key: string
  label: string
  type: 'text' | 'number' | 'select' | 'textarea' | 'expression'
  required: boolean
  options?: string[]
  default?: string | number
}

export interface ServerNodeDef {
  type: string
  label: string
  category: string
  desc: string
  inputs: number
  outputs: number
  fields: ServerFieldDef[]
}

export async function fetchNodeTypes(): Promise<Paged<ServerNodeDef>> {
  const res = await api<{ items: ServerNodeDef[] }>('/api/v1/node-types')
  return { items: res.items, total: res.items.length }
}

export interface GraphIssue {
  nodeKey?: string
  level: 'error' | 'warn'
  msg: string
}

export interface GraphForSave {
  name?: string
  description?: string
  category?: string
  nodes: Array<{
    key: string
    type: string
    label: string
    config: Record<string, unknown>
    position: { x: number; y: number }
  }>
  edges: Array<{ source: string; target: string; branch?: string }>
}

export interface CreatePlaybookResult {
  id: string
  version: number
}

export async function validateGraph(graph: GraphForSave): Promise<{ valid: boolean; issues: GraphIssue[] }> {
  return api<{ valid: boolean; issues: GraphIssue[] }>('/api/v1/playbooks/validate', {
    method: 'POST', body: { graph },
  })
}

export async function createPlaybook(body: {
  name: string; description?: string; category?: string; graph: GraphForSave
}): Promise<CreatePlaybookResult> {
  return api<CreatePlaybookResult>('/api/v1/playbooks', { method: 'POST', body })
}

export async function addPlaybookVersion(playbookId: string, graph: GraphForSave): Promise<{ version: number }> {
  return api<{ version: number }>(`/api/v1/playbooks/${playbookId}/versions`, { method: 'POST', body: { graph } })
}

export interface PlaybookGraph {
  playbook: PlaybookSummary
  version: number
  graph: {
    nodes: Array<{
      key: string; type: string; label: string
      config: Record<string, unknown>; position: { x: number; y: number }
    }>
    edges: Array<{ source: string; target: string; branch?: string }>
  }
}

export async function fetchPlaybookGraph(playbookId: string): Promise<PlaybookGraph> {
  const raw = await api<{
    playbook: Record<string, unknown>
    version: number
    graph: PlaybookGraph['graph']
  }>(`/api/v1/playbooks/${playbookId}`)
  return {
    playbook: mapPlaybook(raw.playbook as Record<string, unknown>),
    version: raw.version,
    graph: raw.graph,
  }
}

// ---- integrations (Phase 4 connector framework) ----

export interface IntegrationRow {
  key: string
  name: string
  category: string
  mode: 'fixture' | 'live'
  enabled: boolean
  baseUrl?: string
  rateLimitPerMin: number
  timeoutMs: number
  hasCredential: boolean
  credentialId?: string
  lastHealthAt?: number
  healthStatus: string
  healthLatencyMs?: number
  callsToday: number
  cachedCalls: number
  errorsToday: number
}

export async function fetchIntegrations(): Promise<Paged<IntegrationRow>> {
  const res = await api<{ items: IntegrationRow[] }>('/api/v1/integrations')
  return { items: res.items.map((i) => ({ ...i, lastHealthAt: i.lastHealthAt ? Date.parse(String(i.lastHealthAt)) : undefined })), total: res.items.length }
}

export async function testIntegration(key: string): Promise<{ status: string; latencyMs: number }> {
  return api<{ status: string; latencyMs: number }>(`/api/v1/integrations/${key}/test`, { method: 'POST', body: {} })
}

export async function setIntegrationMode(key: string, mode: string, enabled?: boolean): Promise<void> {
  await api(`/api/v1/integrations/${key}`, { method: 'PATCH', body: { mode, ...(enabled !== undefined ? { enabled } : {}) } })
}

// Full config update: mode, environment-specific base URL and the linked
// vault credential (empty string clears it).
export async function updateIntegration(key: string, cfg: {
  mode?: string
  enabled?: boolean
  baseUrl?: string
  credentialId?: string
}): Promise<void> {
  await api(`/api/v1/integrations/${key}`, { method: 'PATCH', body: cfg })
}

export interface ConnectorCall {
  action: string
  status: string
  latencyMs: number
  params: string
  ts: number
}

export async function fetchIntegrationUsage(key: string): Promise<Paged<ConnectorCall>> {
  const res = await api<{ items: Array<Omit<ConnectorCall, 'ts'> & { ts: string }> }>(`/api/v1/integrations/${key}/usage`)
  return { items: res.items.map((c) => ({ ...c, ts: Date.parse(c.ts) })), total: res.items.length }
}

// ---- credentials (vault) ----

export interface CredentialRow {
  id: string
  name: string
  type: string
  masked: string
  createdAt: number
  lastRotated: number
  lastUsed?: number
}

export async function fetchCredentials(): Promise<Paged<CredentialRow>> {
  const res = await api<{ items: CredentialRow[] }>('/api/v1/credentials')
  return {
    items: res.items.map((c) => ({
      ...c, createdAt: Date.parse(String(c.createdAt)), lastRotated: Date.parse(String(c.lastRotated)),
      lastUsed: c.lastUsed ? Date.parse(String(c.lastUsed)) : undefined,
    })),
    total: res.items.length,
  }
}

export async function createCredential(name: string, type: string, secret: string): Promise<{ id: string; masked: string }> {
  return api<{ id: string; masked: string }>('/api/v1/credentials', { method: 'POST', body: { name, type, secret } })
}

export async function rotateCredential(id: string): Promise<{ masked: string }> {
  return api<{ masked: string }>(`/api/v1/credentials/${id}/rotate`, { method: 'POST', body: {} })
}

// ---- admin maintenance ----

// Activity-data reset (Settings → Danger zone). Wipes alerts, incidents,
// executions, approvals, notifications, audit, connector calls and sessions;
// keeps users, integrations, vault credentials, webhook sources and playbooks;
// the backend re-seeds the demo dataset in the same request.
export async function resetData(includeDemo = true): Promise<{ ok: boolean; rowsCleared: number; reseeded: boolean; alertsNow: number }> {
  return api<{ ok: boolean; rowsCleared: number; reseeded: boolean; alertsNow: number }>(
    '/api/v1/admin/reset-data', { method: 'POST', body: { includeDemo } })
}

// ---- notification channels (Discord / Slack / generic outbound fanout) ----

export interface NotificationChannel {
  id: string
  name: string
  kind: 'discord' | 'slack' | 'generic'
  targetUrl: string
  minSev: string
  enabled: boolean
  createdAt: string
}

export async function fetchChannels(): Promise<Paged<NotificationChannel>> {
  const res = await api<{ items: NotificationChannel[] }>('/api/v1/notification-channels')
  return { items: res.items, total: res.items.length }
}

export async function createChannel(c: { name: string; kind: string; targetUrl: string; minSeverity: string }): Promise<NotificationChannel> {
  return api<NotificationChannel>('/api/v1/notification-channels', { method: 'POST', body: c })
}

export async function deleteChannel(id: string): Promise<void> {
  await api(`/api/v1/notification-channels/${id}`, { method: 'DELETE', body: {} })
}

export async function setChannelEnabled(id: string, enabled: boolean): Promise<void> {
  await api(`/api/v1/notification-channels/${id}`, { method: 'PATCH', body: { enabled } })
}

export async function testChannel(id: string): Promise<void> {
  await api(`/api/v1/notification-channels/${id}/test`, { method: 'POST', body: {} })
}

// ---- alert enrichment ----

export interface EnrichmentResult {
  verdict: string
  sources: string[]
  results: Array<Record<string, unknown>>
  enrichedAt: string
}

export interface EnrichedIndicator {
  id: string
  type: string
  value: string
  confidence: number
  tlp: string
  enrichment?: EnrichmentResult
}

export async function enrichAlert(alertId: string): Promise<{ enriched: number; indicators: EnrichedIndicator[] }> {
  return api<{ enriched: number; indicators: EnrichedIndicator[] }>(`/api/v1/alerts/${alertId}/enrich`, { method: 'POST', body: {} })
}

// ---- approvals (Phase 5) ----

export interface ApprovalRow {
  id: string
  action: string
  detail: string
  severity: string
  playbookName: string
  executionId: string
  state: string
  requestedAt: string
  expiresAt: string
  decidedBy: string
  decidedAt?: string
  comment: string
}

export async function fetchApprovals(state = 'pending'): Promise<Paged<ApprovalRow>> {
  const res = await api<{ items: ApprovalRow[] }>(`/api/v1/approvals?state=${state}`)
  return { items: res.items, total: res.items.length }
}

export async function decideApproval(id: string, decision: string, comment: string): Promise<void> {
  await api(`/api/v1/approvals/${id}/decide`, { method: 'POST', body: { decision, comment } })
}

export async function fetchReport(report: string): Promise<string> {
  return api<string>(`/api/v1/reports/${report}`, { raw: true })
}

// ---- audit ----

export interface AuditRow {
  id: string
  ts: number
  actor: string
  action: string
  target: string
  ip: string
  prevHash: string
  rowHash: string
}

export async function fetchAudit(limit = 50, offset = 0, action = ''): Promise<Paged<AuditRow>> {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset) })
  if (action) params.set('action', action)
  const res = await api<Paged<AuditRow>>(`/api/v1/audit?${params.toString()}`)
  return { items: res.items.map((r) => ({ ...r, ts: Date.parse(String(r.ts)) })), total: res.total }
}

export async function verifyAudit(): Promise<{ valid: boolean; count: number; brokeAt?: string; lastHash: string }> {
  return api<{ valid: boolean; count: number; brokeAt?: string; lastHash: string }>('/api/v1/audit/verify')
}

export { API_BASE, clearTokens }
