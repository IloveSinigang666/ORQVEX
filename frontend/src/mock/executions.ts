import { NOW, MIN, HOUR, DAY, mulberry32 } from '../lib/utils'
import { NODE_SETS } from './nodesets'
import type { Execution, NodeRun, NodeRunStatus, ExecStatus, Playbook } from './types'

const rnd = mulberry32(777)

// ---- Playbooks (the 12 default templates) --------------------------------------

export const PLAYBOOKS: Playbook[] = [
  { id: 'pb-suspicious-ip', name: 'Suspicious IP Investigation', description: 'Enrich an IP across AbuseIPDB, VirusTotal and OTX; open a case and request a firewall block when the abuse score is high.', category: 'Threat response', version: 3, versionCount: 3, enabled: true, isTemplate: true, hasGraph: true, estimatedMinutes: 22,
    stats: { runs: 412, successRate: 96.1, avgMs: 8400, lastRun: NOW - 26 * MIN } },
  { id: 'pb-phishing', name: 'Phishing Email Analysis', description: 'Analyze authorized test messages: extract URLs, check reputation, open a case and assign mailbox purge tasks.', category: 'Email security', version: 3, versionCount: 4, enabled: true, isTemplate: true, hasGraph: true, estimatedMinutes: 35,
    stats: { runs: 188, successRate: 94.7, avgMs: 11200, lastRun: NOW - 3.1 * HOUR } },
  { id: 'pb-hash', name: 'File Hash Reputation Enrichment', description: 'Look up file hashes in VirusTotal and MISP, attach verdicts to the alert, and request quarantine on high-confidence hits.', category: 'Malware', version: 2, versionCount: 2, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 18,
    stats: { runs: 305, successRate: 97.4, avgMs: 6100, lastRun: NOW - 2.2 * HOUR } },
  { id: 'pb-auth-failure', name: 'Repeated Authentication Failure Investigation', description: 'Correlate auth failures per account, detect spraying patterns (T1110), enrich source IPs, and propose account containment.', category: 'Identity', version: 4, versionCount: 5, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 40,
    stats: { runs: 96, successRate: 91.7, avgMs: 15600, lastRun: NOW - 1.6 * HOUR } },
  { id: 'pb-vuln', name: 'Vulnerability Intelligence Enrichment', description: 'Pull new CVEs, match them against the asset inventory, and generate prioritized remediation tasks.', category: 'Vulnerability', version: 1, versionCount: 2, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 25,
    stats: { runs: 64, successRate: 98.4, avgMs: 9800, lastRun: NOW - 14 * HOUR } },
  { id: 'pb-critical-triage', name: 'Critical SIEM Alert Triage', description: 'Deduplicate and triage critical SIEM alerts, correlate related events, and open high-priority incidents.', category: 'Triage', version: 5, versionCount: 6, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 30,
    stats: { runs: 541, successRate: 95.2, avgMs: 7300, lastRun: NOW - 52 * MIN } },
  { id: 'pb-endpoint-review', name: 'Endpoint Security Incident Review', description: 'Review EDR detection chains, link related alerts, and request host isolation when C2 activity is confirmed.', category: 'Endpoint', version: 2, versionCount: 3, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 45,
    stats: { runs: 57, successRate: 93.0, avgMs: 21400, lastRun: NOW - 3.9 * HOUR } },
  { id: 'pb-dedup', name: 'Duplicate Alert Correlation', description: 'Group duplicate alerts by dedup key and correlation ID, merge them into existing cases, and suppress noise.', category: 'Triage', version: 2, versionCount: 2, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 12,
    stats: { runs: 723, successRate: 99.0, avgMs: 3100, lastRun: NOW - 12 * MIN } },
  { id: 'pb-ti-sync', name: 'Threat Intelligence Feed Synchronization', description: 'Scheduled sync of MISP events and ThreatFox IOCs into the platform indicator store.', category: 'Intelligence', version: 1, versionCount: 1, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 0,
    stats: { runs: 214, successRate: 97.2, avgMs: 32800, lastRun: NOW - 1.2 * HOUR } },
  { id: 'pb-reporting', name: 'Automated Incident Reporting', description: 'Generate incident summary reports from timelines, enrichments and approvals; distribute via email.', category: 'Reporting', version: 1, versionCount: 1, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 20,
    stats: { runs: 88, successRate: 100, avgMs: 5400, lastRun: NOW - 6 * HOUR } },
  { id: 'pb-approval', name: 'Analyst Approval Workflow', description: 'Generic approval gate pattern: pause a consequential action until an authorized analyst decides.', category: 'Governance', version: 2, versionCount: 2, enabled: true, isTemplate: true, hasGraph: false, estimatedMinutes: 0,
    stats: { runs: 143, successRate: 89.5, avgMs: 46200, lastRun: NOW - 2.4 * HOUR } },
  { id: 'pb-notify', name: 'Security Notification Delivery', description: 'Fan out formatted notifications to Slack, Teams and email with severity-based routing.', category: 'Notifications', version: 1, versionCount: 1, enabled: false, isTemplate: true, hasGraph: false, estimatedMinutes: 0,
    stats: { runs: 265, successRate: 98.1, avgMs: 2400, lastRun: NOW - 5 * HOUR } },
]

export const PLAYBOOK_BY_ID = Object.fromEntries(PLAYBOOKS.map((p) => [p.id, p]))

// ---- Node run generation ------------------------------------------------------------

function mkLogs(kind: string, label: string, status: NodeRunStatus, attempt: number): string[] {
  const t = new Date(NOW - Math.floor(rnd() * DAY)).toISOString()
  const lines: string[] = []
  if (kind.startsWith('trigger')) {
    lines.push(`[${t}] trigger fired (source=webhook, signature=verified)`)
  } else if (kind.startsWith('intel')) {
    lines.push(`[${t}] GET https://api.abuseipdb.com/api/v2/check (cached: no)`)
    lines.push(`[${t}] 200 OK (${Math.floor(rnd() * 400) + 80}ms)`)
    lines.push(`[${t}] redacted credential ref: vault:cred-abuseipdb`)
  } else if (kind.startsWith('approval')) {
    lines.push(`[${t}] approval gate opened (roles: approver, admin; ttl: 4h)`)
    lines.push(`[${t}] execution state persisted → waiting_for_approval`)
  } else if (kind.startsWith('response')) {
    lines.push(`[${t}] SIMULATION MODE - no live system contacted`)
    lines.push(`[${t}] action record created: ${label} (audited)`)
  } else if (kind.startsWith('notify')) {
    lines.push(`[${t}] POST https://hooks.slack.com/services/… (payload redacted)`)
    lines.push(`[${t}] 200 OK - delivered to #soc-alerts`)
  } else {
    lines.push(`[${t}] node executed (input size: ${Math.floor(rnd() * 900) + 100} B)`)
  }
  if (status === 'failed') {
    lines.push(`[${t}] ERROR: upstream timeout after 10s (attempt ${attempt})`)
  }
  if (attempt > 1 && status === 'succeeded') {
    lines.push(`[${t}] retry attempt ${attempt} after backoff - succeeded`)
  }
  return lines
}

function mkNodeRuns(seed: number, status: ExecStatus, playbookId?: string): NodeRun[] {
  const r = mulberry32(seed)
  const ids = Object.keys(NODE_SETS).filter((k) => k !== 'default')
  const set = (playbookId && NODE_SETS[playbookId]) || NODE_SETS[ids[seed % ids.length]] || NODE_SETS.default
  const n = set.length
  const failAt = status === 'failed' ? Math.max(1, Math.floor(r() * n)) : -1
  const timeoutAt = status === 'timed_out' ? Math.max(1, Math.floor(r() * n)) : -1
  const approvalAt = set.findIndex(([k]) => k.startsWith('approval'))
  const stoppedAt = status === 'running' ? Math.floor(r() * n) : n
  const out: NodeRun[] = []
  for (let i = 0; i < n; i++) {
    const [kind, label, cat] = set[i]
    let st: NodeRunStatus = 'succeeded'
    if (i >= stoppedAt) st = status === 'running' ? (i === stoppedAt ? 'running' : 'pending') : 'skipped'
    if (i === failAt) st = 'failed'
    if (i === timeoutAt) st = 'timed_out'
    if (i === approvalAt && (status === 'waiting_approval' || status === 'completed')) st = 'waiting_approval'
    const attempt = (st === 'succeeded' && r() < 0.12) || (st === 'failed' && r() < 0.6) ? 2 : 1
    out.push({
      id: `nr-${seed}-${i}`, nodeId: `${kind}-${i}`, label, kind: cat,
      status: st,
      startedAt: NOW - Math.floor((n - i) * (30 + r() * 90)) * 1000,
      durMs: Math.floor(r() * 4000) + (kind.startsWith('intel') ? 1500 : 200),
      attempt,
      logs: mkLogs(kind, label, st, attempt),
      error: st === 'failed' ? 'Upstream timeout after 10s - SIEM did not respond' : st === 'timed_out' ? 'Node exceeded configured timeout (30s)' : undefined,
    })
  }
  return out
}

const EXEC_STATUSES: Array<[ExecStatus, number]> = [
  ['completed', 74], ['failed', 9], ['waiting_approval', 6], ['running', 4], ['cancelled', 4], ['timed_out', 3],
]

function pickStatus(): ExecStatus {
  const roll = rnd() * 100
  let acc = 0
  for (const [s, w] of EXEC_STATUSES) { acc += w; if (roll < acc) return s }
  return 'completed'
}

export const EXECUTIONS: Execution[] = Array.from({ length: 46 }, (_, i) => {
  const pb = PLAYBOOKS[Math.floor(rnd() * PLAYBOOKS.length)]
  const status = i < 3 ? (i === 0 ? 'running' : i === 1 ? 'waiting_approval' : 'queued') : pickStatus()
  const startedAt = NOW - Math.floor(rnd() * 13 * DAY + i * 40 * MIN)
  const nodeRuns = mkNodeRuns(i + 10, status, pb.id)
  const done = status === 'completed' || status === 'failed' || status === 'cancelled' || status === 'timed_out'
  return {
    id: `exe-${String(114 - i).padStart(4, '0')}`,
    playbookId: pb.id,
    playbookName: pb.name,
    version: pb.version,
    trigger: (['webhook', 'manual', 'schedule', 'alert'] as const)[Math.floor(rnd() * 4)],
    triggerRef: pb.id === 'pb-suspicious-ip' ? 'ALT-4129' : undefined,
    alertId: rnd() < 0.6 ? `ALT-${4100 + Math.floor(rnd() * 30)}` : undefined,
    status,
    startedAt,
    endedAt: done ? startedAt + pb.stats.avgMs + Math.floor(rnd() * 4000) : undefined,
    durMs: done ? pb.stats.avgMs + Math.floor(rnd() * 4000) : undefined,
    nodeRuns,
    sim: rnd() < 0.2,
  }
}).sort((a, b) => b.startedAt - a.startedAt)

// ---- Dashboard aggregates ---------------------------------------------------------

export const EXEC_TREND = Array.from({ length: 14 }, (_, i) => {
  const day = NOW - (13 - i) * DAY
  const base = 60 + Math.round(rnd() * 40) + (i > 9 ? 25 : 0)
  return {
    ts: day,
    label: new Date(day).toLocaleDateString(undefined, { month: 'short', day: 'numeric' }),
    completed: Math.round(base * 0.82),
    failed: Math.round(base * 0.09),
    approvals: Math.round(base * 0.09),
  }
})

export const FAILURE_CATEGORIES = [
  { name: 'Upstream timeout', count: 31 },
  { name: 'Auth failure (401/403)', count: 18 },
  { name: 'Rate limited', count: 12 },
  { name: 'Validation error', count: 9 },
  { name: 'Approval expired', count: 7 },
  { name: 'Connector unreachable', count: 4 },
]

export const MTTR_TREND = Array.from({ length: 12 }, (_, i) => ({
  label: `W${i + 1}`,
  mttr: 210 - i * 8 + Math.round(rnd() * 18),
}))

export const TIME_SAVED_SERIES = Array.from({ length: 14 }, (_, i) => {
  const acc = EXEC_TREND.slice(0, i + 1).reduce((s, d) => s + d.completed, 0)
  return { label: EXEC_TREND[i].label, hours: +(acc * 0.31).toFixed(1) }
})
