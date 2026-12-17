import { NOW, HOUR, DAY, mulberry32 } from '../lib/utils'
import type {
  AppUser, Integration, Credential, Approval, NotificationItem, AuditEntry, Incident,
} from './types'

// ---- Users & roles -----------------------------------------------------------

export const USERS: AppUser[] = [
  { id: 'usr-01', name: 'Tristan Reyes', email: 't.reyes@company.com', role: 'admin', active: true, lastActive: NOW - 2 * 60_000 },
  { id: 'usr-02', name: 'Maya Chen', email: 'm.chen@company.com', role: 'analyst', active: true, lastActive: NOW - 14 * 60_000 },
  { id: 'usr-03', name: 'Derek Okafor', email: 'd.okafor@company.com', role: 'analyst', active: true, lastActive: NOW - 47 * 60_000 },
  { id: 'usr-04', name: 'Sarah Lindqvist', email: 's.lindqvist@company.com', role: 'approver', active: true, lastActive: NOW - 3 * HOUR },
  { id: 'usr-05', name: 'Jonas Weber', email: 'j.weber@company.com', role: 'viewer', active: false, lastActive: NOW - 9 * DAY },
]

export const PERMISSIONS = [
  'alerts.read', 'alerts.write', 'alerts.assign',
  'incidents.read', 'incidents.write', 'incidents.close',
  'playbooks.read', 'playbooks.edit', 'playbooks.run',
  'executions.read', 'executions.cancel',
  'approvals.decide', 'integrations.manage', 'vault.read', 'vault.write',
  'settings.manage', 'audit.read',
]

export const ROLE_MATRIX: Record<string, Record<string, boolean>> = {
  admin: Object.fromEntries(PERMISSIONS.map((p) => [p, true])),
  approver: Object.fromEntries(PERMISSIONS.map((p) => [
    p,
    ['alerts.read', 'incidents.read', 'playbooks.read', 'executions.read', 'approvals.decide', 'vault.read', 'audit.read'].includes(p),
  ])),
  analyst: Object.fromEntries(PERMISSIONS.map((p) => [
    p,
    !['settings.manage', 'vault.write', 'integrations.manage'].includes(p),
  ])),
  viewer: Object.fromEntries(PERMISSIONS.map((p) => [
    p,
    ['alerts.read', 'incidents.read', 'playbooks.read', 'executions.read'].includes(p),
  ])),
}

export const USER_BY_NAME = Object.fromEntries(USERS.map((u) => [u.name, u]))

// ---- Integrations -------------------------------------------------------------

export const INTEGRATIONS: Integration[] = [
  { id: 'int-wazuh', name: 'Wazuh SIEM', category: 'siem', status: 'healthy', enabled: true, latencyMs: 142, callsToday: 8412, rateLimitUsed: 34, lastCheck: NOW - 40_000,
    description: 'Primary SIEM - alert ingestion & historical search', authType: 'api_key', fixtures: false, allowedDomains: ['wazuh.corp.internal'] },
  { id: 'int-splunk', name: 'Splunk ES', category: 'siem', status: 'healthy', enabled: true, latencyMs: 210, callsToday: 1204, rateLimitUsed: 12, lastCheck: NOW - 65_000,
    description: 'Notable event polling & search', authType: 'api_key', fixtures: false, allowedDomains: ['splunk.corp.internal'] },
  { id: 'int-cs', name: 'CrowdStrike Falcon', category: 'edr', status: 'healthy', enabled: true, latencyMs: 98, callsToday: 3421, rateLimitUsed: 21, lastCheck: NOW - 30_000,
    description: 'Endpoint detections & simulated containment', authType: 'oauth', fixtures: false, allowedDomains: ['api.crowdstrike.com'] },
  { id: 'int-s1', name: 'SentinelOne', category: 'edr', status: 'degraded', enabled: true, latencyMs: 1874, callsToday: 188, rateLimitUsed: 91, lastCheck: NOW - 120_000,
    description: 'Secondary EDR - degraded (rate limit pressure)', authType: 'api_key', fixtures: false, allowedDomains: ['api.sentinelone.net'] },
  { id: 'int-abuseipdb', name: 'AbuseIPDB', category: 'tip', status: 'healthy', enabled: true, latencyMs: 385, callsToday: 2140, rateLimitUsed: 43, lastCheck: NOW - 55_000,
    description: 'IP reputation & abuse confidence', authType: 'api_key', fixtures: true, allowedDomains: ['api.abuseipdb.com'] },
  { id: 'int-vt', name: 'VirusTotal', category: 'tip', status: 'healthy', enabled: true, latencyMs: 512, callsToday: 1834, rateLimitUsed: 61, lastCheck: NOW - 50_000,
    description: 'File hash & URL reputation', authType: 'api_key', fixtures: true, allowedDomains: ['www.virustotal.com'] },
  { id: 'int-otx', name: 'AlienVault OTX', category: 'tip', status: 'healthy', enabled: true, latencyMs: 447, callsToday: 977, rateLimitUsed: 18, lastCheck: NOW - 80_000,
    description: 'Open threat intelligence pulses', authType: 'api_key', fixtures: true, allowedDomains: ['otx.alienvault.com'] },
  { id: 'int-misp', name: 'MISP', category: 'tip', status: 'healthy', enabled: true, latencyMs: 168, callsToday: 412, rateLimitUsed: 8, lastCheck: NOW - 45_000,
    description: 'Internal threat sharing platform', authType: 'api_key', fixtures: false, allowedDomains: ['misp.corp.internal'] },
  { id: 'int-threatfox', name: 'ThreatFox', category: 'tip', status: 'healthy', enabled: true, latencyMs: 391, callsToday: 214, rateLimitUsed: 5, lastCheck: NOW - 90_000,
    description: 'IOC database search', authType: 'api_key', fixtures: true, allowedDomains: ['threatfox.abuse.ch'] },
  { id: 'int-mitre', name: 'MITRE ATT&CK', category: 'tip', status: 'healthy', enabled: true, latencyMs: 12, callsToday: 655, rateLimitUsed: 2, lastCheck: NOW - 35_000,
    description: 'Technique & tactic reference (local bundle)', authType: 'none', fixtures: false, allowedDomains: ['local:attack-bundle'] },
  { id: 'int-slack', name: 'Slack', category: 'notify', status: 'healthy', enabled: true, latencyMs: 233, callsToday: 431, rateLimitUsed: 14, lastCheck: NOW - 60_000,
    description: 'SOC notifications & escalations', authType: 'oauth', fixtures: false, allowedDomains: ['hooks.slack.com'] },
  { id: 'int-teams', name: 'Microsoft Teams', category: 'notify', status: 'disabled', enabled: false, latencyMs: 0, callsToday: 0, rateLimitUsed: 0, lastCheck: NOW - 4 * HOUR,
    description: 'IT & management channel notifications', authType: 'hmac', fixtures: false, allowedDomains: ['outlook.office.com'] },
  { id: 'int-smtp', name: 'Email (SMTP)', category: 'notify', status: 'healthy', enabled: true, latencyMs: 344, callsToday: 96, rateLimitUsed: 3, lastCheck: NOW - 70_000,
    description: 'Reports & stakeholder communication', authType: 'basic', fixtures: false, allowedDomains: ['smtp.corp.internal'] },
  { id: 'int-jira', name: 'Jira', category: 'ticketing', status: 'error', enabled: true, latencyMs: 0, callsToday: 12, rateLimitUsed: 1, lastCheck: NOW - 300_000,
    description: 'Ticket sync for incident tasks', authType: 'api_key', fixtures: false, allowedDomains: ['company.atlassian.net'] },
]

// ---- Credential vault ----------------------------------------------------------

export const CREDENTIALS: Credential[] = [
  { id: 'cred-abuseipdb', name: 'AbuseIPDB production key', integrationId: 'int-abuseipdb', type: 'api_key', masked: '••••••••••••7f2a', secret: 'demo-abuseipdb-4471a902c8e34d17', createdAt: NOW - 120 * DAY, lastRotated: NOW - 21 * DAY, lastUsed: NOW - 3 * 60_000 },
  { id: 'cred-vt', name: 'VirusTotal premium key', integrationId: 'int-vt', type: 'api_key', masked: '••••••••••••c904', secret: 'demo-virustotal-8831d0be77a2f401', createdAt: NOW - 240 * DAY, lastRotated: NOW - 60 * DAY, lastUsed: NOW - 8 * 60_000 },
  { id: 'int-cs-01', name: 'Falcon OAuth client', integrationId: 'int-cs', type: 'oauth2', masked: '••••••••••••31be', secret: 'demo-falcon-f3a9…', createdAt: NOW - 365 * DAY, lastRotated: NOW - 5 * DAY, lastUsed: NOW - 60_000 },
  { id: 'cred-wazuh', name: 'Wazuh API credentials', integrationId: 'int-wazuh', type: 'basic', masked: '••••••••••••aa12', secret: 'demo-wazuh-d0f2…', createdAt: NOW - 180 * DAY, lastRotated: NOW - 30 * DAY, lastUsed: NOW - 90_000 },
  { id: 'cred-slack', name: 'Slack bot token', integrationId: 'int-slack', type: 'oauth2', masked: '••••••••••••8e77', secret: 'demo-slack-2291-…', createdAt: NOW - 90 * DAY, lastRotated: NOW - 12 * DAY, lastUsed: NOW - 15 * 60_000 },
  { id: 'cred-webhook-out', name: 'Outbound webhook signing secret', integrationId: 'int-teams', type: 'hmac_secret', masked: '••••••••••••5d33', secret: 'demo-webhook-9a8b…', createdAt: NOW - 60 * DAY, lastRotated: NOW - 60 * DAY },
]

// ---- Approvals -------------------------------------------------------------------

export const APPROVALS: Approval[] = [
  { id: 'apr-01', action: 'Block IP on perimeter firewall', detail: '185.220.101.45 - AbuseIPDB confidence 100, Tor exit node. Rule TTL 24h on pfSense HQ.', severity: 'critical', requestedBy: 'Suspicious IP Investigation v3', playbookName: 'Suspicious IP Investigation', executionId: 'exe-0112', alertRef: 'ALT-4129', createdAt: NOW - 26 * 60_000, expiresAt: NOW + 3.5 * HOUR, state: 'pending' },
  { id: 'apr-02', action: 'Isolate endpoint WS-FIN-2041', detail: 'CrowdStrike detected C2 beaconing (T1071). Network containment until analyst review.', severity: 'critical', requestedBy: 'Endpoint Security Incident Review v2', playbookName: 'Endpoint Security Incident Review', executionId: 'exe-0114', alertRef: 'ALT-4131', createdAt: NOW - 52 * 60_000, expiresAt: NOW + 2 * HOUR + 8 * 60_000, state: 'pending' },
  { id: 'apr-03', action: 'Disable account svc_backup', detail: '47 failed authentications from 3 countries in 10 minutes (T1110). Disable Entra ID account.', severity: 'high', requestedBy: 'Repeated Auth Failure Investigation v4', playbookName: 'Repeated Authentication Failure Investigation', executionId: 'exe-0110', alertRef: 'ALT-4122', createdAt: NOW - 1.6 * HOUR, expiresAt: NOW + 40 * 60_000, state: 'pending' },
  { id: 'apr-04', action: 'Quarantine file on LT-ENG-117', detail: 'SHA256 e3b0c4…b855 matched 41/70 engines (T1204). Quarantine pending approval.', severity: 'high', requestedBy: 'File Hash Reputation Enrichment v2', playbookName: 'File Hash Reputation Enrichment', executionId: 'exe-0108', alertRef: 'ALT-4118', createdAt: NOW - 2.2 * HOUR, expiresAt: NOW + 20 * 60_000, state: 'pending' },
  { id: 'apr-05', action: 'Send takedown request', detail: 'Phishing domain invoice-desk[.]top hosted at AS200651. Notify registrar abuse desk.', severity: 'medium', requestedBy: 'Phishing Email Analysis v3', playbookName: 'Phishing Email Analysis', executionId: 'exe-0105', alertRef: 'ALT-4107', createdAt: NOW - 3.1 * HOUR, expiresAt: NOW + 55 * 60_000, state: 'pending' },
]

export const APPROVAL_HISTORY: Approval[] = [
  { id: 'aprh-01', action: 'Block IP 45.133.1.87', detail: 'Approved - added to perimeter deny list (TTL 7d).', severity: 'high', requestedBy: 'Suspicious IP Investigation v3', playbookName: 'Suspicious IP Investigation', createdAt: NOW - 28 * HOUR, expiresAt: NOW - 24 * HOUR, state: 'approved', decidedBy: 'Sarah Lindqvist', decidedAt: NOW - 27.8 * HOUR, comment: 'Confirmed malicious via MISP event 4471.' },
  { id: 'aprh-02', action: 'Isolate host SRV-EXCH02', detail: 'Rejected - production mail server, escalate to change window instead.', severity: 'critical', requestedBy: 'Endpoint Security Incident Review v2', playbookName: 'Endpoint Security Incident Review', createdAt: NOW - 2.1 * DAY, expiresAt: NOW - 1.9 * DAY, state: 'rejected', decidedBy: 'Sarah Lindqvist', decidedAt: NOW - 2 * DAY, comment: 'Too disruptive. Schedule maintenance window with IT first.' },
  { id: 'aprh-03', action: 'Block domain cdn-metrics[.]com', detail: 'Approved - DNS sinkhole applied on dns-corp-01.', severity: 'high', requestedBy: 'Phishing Email Analysis v3', playbookName: 'Phishing Email Analysis', createdAt: NOW - 3 * DAY, expiresAt: NOW - 2.8 * DAY, state: 'approved', decidedBy: 'Tristan Reyes', decidedAt: NOW - 2.9 * DAY, comment: '' },
  { id: 'aprh-04', action: 'Disable account j.weber', detail: 'Expired - no decision within TTL. Escalated to CISO per policy.', severity: 'medium', requestedBy: 'Repeated Auth Failure Investigation v4', playbookName: 'Repeated Authentication Failure Investigation', createdAt: NOW - 5 * DAY, expiresAt: NOW - 4.8 * DAY, state: 'expired' },
  { id: 'aprh-05', action: 'Quarantine file on DB-PROD-03', detail: 'Approved - file quarantined, EDR reference EDR-88121.', severity: 'critical', requestedBy: 'File Hash Reputation Enrichment v2', playbookName: 'File Hash Reputation Enrichment', createdAt: NOW - 6 * DAY, expiresAt: NOW - 5.8 * DAY, state: 'approved', decidedBy: 'Sarah Lindqvist', decidedAt: NOW - 5.9 * DAY, comment: 'Ransomware precursor - good catch.' },
]

// ---- Notifications ------------------------------------------------------------

export const NOTIFICATIONS: NotificationItem[] = [
  { id: 'ntf-01', ts: NOW - 12 * 60_000, title: 'Approval required', body: 'Block IP 185.220.101.45 on pfSense HQ - expires in 3h 30m', read: false, kind: 'approval' },
  { id: 'ntf-02', ts: NOW - 30 * 60_000, title: 'Execution failed', body: 'Critical SIEM Alert Triage v5 - node "EDR: fetch alerts" timed out', read: false, kind: 'execution' },
  { id: 'ntf-03', ts: NOW - 54 * 60_000, title: 'New incident', body: 'INC-2026-0142 created by playbook - credential stuffing against VPN gateway', read: false, kind: 'incident' },
  { id: 'ntf-04', ts: NOW - 2.5 * HOUR, title: 'Jira integration error', body: 'Authentication failed (401) - check credential cred-jira', read: true, kind: 'system' },
  { id: 'ntf-05', ts: NOW - 5 * HOUR, title: 'Execution completed', body: 'TI Feed Synchronization - 214 indicators synced from MISP', read: true, kind: 'execution' },
  { id: 'ntf-06', ts: NOW - 8 * HOUR, title: 'Approval granted', body: 'Sarah Lindqvist approved: Block IP 45.133.1.87', read: true, kind: 'approval' },
]

// ---- Audit log -------------------------------------------------------------------

const rnd = mulberry32(42)
const AUDIT_ACTIONS = [
  ['Tristan Reyes', 'playbook.version.publish', 'Suspicious IP Investigation v3'],
  ['Maya Chen', 'alert.assign', 'ALT-4129 → Maya Chen'],
  ['Derek Okafor', 'incident.status', 'INC-2026-0139 → investigating'],
  ['Sarah Lindqvist', 'approval.grant', 'apr: Block IP 45.133.1.87'],
  ['system', 'execution.complete', 'exe-0109 (Phishing Email Analysis v3)'],
  ['Tristan Reyes', 'credential.rotate', 'cred-abuseipdb'],
  ['Maya Chen', 'alert.merge', 'ALT-4115 + ALT-4116 (duplicate)'],
  ['system', 'alert.ingest', 'webhook:wazuh-prod (ALT-4131)'],
  ['Derek Okafor', 'incident.note', 'INC-2026-0141'],
  ['Sarah Lindqvist', 'approval.reject', 'apr: Isolate host SRV-EXCH02'],
  ['Tristan Reyes', 'integration.disable', 'Microsoft Teams'],
  ['system', 'execution.timeout', 'exe-0098 (node: EDR fetch)'],
  ['Maya Chen', 'incident.close', 'INC-2026-0136'],
  ['Tristan Reyes', 'user.invite', 'j.weber@company.com (viewer)'],
]

export const AUDIT: AuditEntry[] = AUDIT_ACTIONS.map(([actor, action, target], i) => ({
  id: `aud-${String(i + 1).padStart(4, '0')}`,
  ts: NOW - (i * 3.7 * HOUR + rnd() * HOUR),
  actor, action, target,
  ip: actor === 'system' ? '127.0.0.1' : `10.4.${Math.floor(rnd() * 4) + 1}.${Math.floor(rnd() * 200) + 10}`,
}))

// ---- Scheduled jobs ---------------------------------------------------------------

export const SCHEDULED_JOBS = [
  { id: 'job-01', name: 'TI feed sync - MISP', cron: '0 */6 * * *', playbook: 'Threat Intelligence Feed Synchronization', enabled: true, lastRun: NOW - 1.2 * HOUR, nextRun: NOW + 4.8 * HOUR, lastStatus: 'completed' },
  { id: 'job-02', name: 'Vulnerability intel refresh', cron: '0 6 * * *', playbook: 'Vulnerability Intelligence Enrichment', enabled: true, lastRun: NOW - 14 * HOUR, nextRun: NOW + 10 * HOUR, lastStatus: 'completed' },
  { id: 'job-03', name: 'Stale alert sweep', cron: '*/30 * * * *', playbook: 'Duplicate Alert Correlation', enabled: true, lastRun: NOW - 12 * 60_000, nextRun: NOW + 18 * 60_000, lastStatus: 'completed' },
  { id: 'job-04', name: 'Weekly exec report', cron: '0 8 * * 1', playbook: 'Automated Incident Reporting', enabled: false, lastRun: NOW - 6 * DAY, nextRun: undefined, lastStatus: 'cancelled' },
]

export function incidentRef(n: number) {
  return `INC-2026-${String(n).padStart(4, '0')}`
}

export const INCIDENT_REFS: Incident[] = []
