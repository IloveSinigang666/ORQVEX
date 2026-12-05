import { NOW, HOUR, DAY, uid } from '../lib/utils'
import { incidentRef } from './data'
import type { Incident, TimelineEntry, EvidenceItem } from './types'

let tlSeq = 0
function tl(ts: number, kind: TimelineEntry['kind'], actor: string, text: string): TimelineEntry {
  tlSeq += 1
  return { id: `tl-${tlSeq}`, ts, kind, actor, text }
}

function ev(name: string, kind: EvidenceItem['kind'], agoH: number, preview?: string, size = '1.8 KB'): EvidenceItem {
  return { id: uid('ev'), kind, name, size, capturedAt: NOW - agoH * HOUR, preview }
}

export const INCIDENTS: Incident[] = [
  {
    id: 'inc-142', ref: incidentRef(142),
    title: 'Credential stuffing against VPN gateway',
    severity: 'critical', priority: 'P1', status: 'investigating',
    assignee: 'Maya Chen', tags: ['brute-force', 'vpn', 'mitre:T1110'],
    alertIds: ['ALT-4129', 'ALT-4122', 'ALT-4118'],
    createdAt: NOW - 5.4 * HOUR, updatedAt: NOW - 22 * 60_000, slaDue: NOW + 2 * HOUR,
    timeline: [
      tl(NOW - 5.4 * HOUR, 'auto', 'Critical SIEM Alert Triage v5', 'Playbook correlated 3 alerts with correlation ID cor-8841 and opened this case.'),
      tl(NOW - 5.1 * HOUR, 'auto', 'Repeated Auth Failure Investigation v4', 'Enrichment: source IP 185.220.101.45 - AbuseIPDB confidence 100, Tor exit node.'),
      tl(NOW - 4.6 * HOUR, 'note', 'Maya Chen', 'Targeting svc_backup and finance_app. Password spray pattern with 12–20 min pauses - consistent with T1110.003.'),
      tl(NOW - 3.9 * HOUR, 'approval', 'Suspicious IP Investigation v3', 'Approval requested: block 185.220.101.45 on perimeter firewall.'),
      tl(NOW - 4.2 * HOUR, 'task', 'Maya Chen', 'Task assigned: audit svc_backup auth history for the past 30 days.'),
    ],
    notes: [
      { id: uid('note'), ts: NOW - 3.2 * HOUR, author: 'Maya Chen', body: 'No successful logins for svc_backup yet - spraying continues. Recommend conditional access tightening after containment.' },
      { id: uid('note'), ts: NOW - 1.1 * HOUR, author: 'Tristan Reyes', body: 'Coordinated with network team: block is staged behind approval #apr-01. Escalation path confirmed with Sarah.' },
    ],
    tasks: [
      { id: uid('tsk'), title: 'Audit svc_backup authentication history (30d)', assignee: 'Derek Okafor', due: NOW + 6 * HOUR, done: false },
      { id: uid('tsk'), title: 'Draft notification to identity team', assignee: 'Maya Chen', due: NOW + 12 * HOUR, done: false },
      { id: uid('tsk'), title: 'Verify MFA coverage for targeted accounts', assignee: 'Maya Chen', due: NOW - 1 * HOUR, done: true },
    ],
    evidence: [
      ev('auth_failure_pattern.csv', 'file', 4.8, 'ts,src_ip,user,result\n… 1,204 rows', '142 KB'),
      ev('abuseipdb_185.220.101.45.json', 'raw', 5.0, '{ "abuseConfidenceScore": 100, "totalReports": 412, "isp": "Tor exit" }'),
    ],
    relatedIds: [incidentRef(138)],
  },
  {
    id: 'inc-141', ref: incidentRef(141),
    title: 'C2 beaconing from marketing workstation',
    severity: 'critical', priority: 'P1', status: 'contained',
    assignee: 'Derek Okafor', tags: ['c2', 'edr', 'mitre:T1071'],
    alertIds: ['ALT-4131', 'ALT-4127'],
    createdAt: NOW - 26 * HOUR, updatedAt: NOW - 3 * HOUR,
    timeline: [
      tl(NOW - 26 * HOUR, 'auto', 'Endpoint Security Incident Review v2', 'Falcon detection chain linked to prior alert - case opened automatically.'),
      tl(NOW - 24 * HOUR, 'note', 'Derek Okafor', 'Periodic DNS queries every 300s to cdn-metrics[.]com. JA3 hash matches known implant.'),
      tl(NOW - 22 * HOUR, 'approval', 'Endpoint Security Incident Review v2', 'Isolation of WS-FIN-2041 requested - approved by Sarah Lindqvist.'),
      tl(NOW - 21.5 * HOUR, 'status', 'Derek Okafor', 'Host isolated via CrowdStrike. Network containment confirmed.'),
      tl(NOW - 3 * HOUR, 'evidence', 'Derek Okafor', 'Memory capture attached to case.'),
    ],
    notes: [
      { id: uid('note'), ts: NOW - 20 * HOUR, author: 'Derek Okafor', body: 'Initial access likely via malicious installer downloaded 2026-11-27. Reimage recommended after forensic capture.' },
    ],
    tasks: [
      { id: uid('tsk'), title: 'Forensic memory capture review', assignee: 'Derek Okafor', due: NOW + 4 * HOUR, done: true },
      { id: uid('tsk'), title: 'Reimage workstation', assignee: 'IT Ops', due: NOW + 20 * HOUR, done: false },
      { id: uid('tsk'), title: 'Block cdn-metrics[.]com org-wide', assignee: 'Derek Okafor', due: NOW - 2 * HOUR, done: true },
    ],
    evidence: [
      ev('beacon_timeline.csv', 'file', 22, 'ts,dst,duration,bytes\n… 412 beacons', '88 KB'),
      ev('memory_capture.bin', 'file', 26, undefined, '2.4 GB'),
      ev('ja3_match.json', 'raw', 23, '{ "ja3": "a0e9f5b6…", "family": "cobalt-strike-like" }'),
    ],
    relatedIds: [incidentRef(139)],
  },
  {
    id: 'inc-140', ref: incidentRef(140),
    title: 'Phishing campaign: fake invoice portal',
    severity: 'high', priority: 'P2', status: 'investigating',
    assignee: 'Derek Okafor', tags: ['phishing', 'mitre:T1566'],
    alertIds: ['ALT-4107', 'ALT-4112'],
    createdAt: NOW - 30 * HOUR, updatedAt: NOW - 6 * HOUR,
    timeline: [
      tl(NOW - 30 * HOUR, 'auto', 'Phishing Email Analysis v3', 'Authorized test message analyzed; URL verdict malicious (VT 14/70).'),
      tl(NOW - 29 * HOUR, 'note', 'Derek Okafor', 'Same template seen in MISP event 4471 - campaign active since Nov 24.'),
      tl(NOW - 8 * HOUR, 'task', 'Derek Okafor', 'Purge mailbox copies across affected users.'),
    ],
    notes: [
      { id: uid('note'), ts: NOW - 28 * HOUR, author: 'Derek Okafor', body: '11 users received the message, 2 clicked (no submission). Credentials NOT harvested - portal is a clone.' },
    ],
    tasks: [
      { id: uid('tsk'), title: 'Mailbox purge for 11 recipients', assignee: 'Derek Okafor', due: NOW + 2 * HOUR, done: false },
      { id: uid('tsk'), title: 'Add domain to DNS blocklist', assignee: 'Maya Chen', due: NOW - 4 * HOUR, done: true },
    ],
    evidence: [
      ev('original_message.eml', 'file', 30, 'Authorized lab test message', '34 KB'),
      ev('url_scan.json', 'raw', 29.9, '{ "positives": 14, "total": 70, "url": "https://invoice-desk[.]top/auth" }'),
    ],
    relatedIds: [],
  },
  {
    id: 'inc-139', ref: incidentRef(139),
    title: 'Ransomware precursor: shadow copy deletion',
    severity: 'critical', priority: 'P1', status: 'eradicated',
    assignee: 'Tristan Reyes', tags: ['ransomware-precursor', 'mitre:T1490'],
    alertIds: ['ALT-4115', 'ALT-4116'],
    createdAt: NOW - 3.2 * DAY, updatedAt: NOW - 18 * HOUR,
    timeline: [
      tl(NOW - 3.2 * DAY, 'auto', 'Critical SIEM Alert Triage v5', 'vssadmin delete shadows executed on DB-PROD-03 - high confidence T1490.'),
      tl(NOW - 3.1 * DAY, 'approval', 'File Hash Reputation Enrichment v2', 'Quarantine approved by Sarah Lindqvist.'),
      tl(NOW - 3 * DAY, 'status', 'Tristan Reyes', 'Binary quarantined, admin session terminated, snapshot protection re-enabled.'),
      tl(NOW - 18 * HOUR, 'note', 'Tristan Reyes', 'Root cause: compromised deployment credential pushed malicious post-install script.'),
    ],
    notes: [],
    tasks: [
      { id: uid('tsk'), title: 'Rotate deployment credentials', assignee: 'Tristan Reyes', due: NOW - 12 * HOUR, done: true },
      { id: uid('tsk'), title: 'Restore verification snapshot', assignee: 'IT Ops', due: NOW - 8 * HOUR, done: true },
    ],
    evidence: [
      ev('process_tree.json', 'raw', 3.1 * 24, '{ "parent": "deploy-agent.exe", "child": "vssadmin.exe", "cmd": "delete shadows /all" }'),
    ],
    relatedIds: [incidentRef(142)],
  },
  {
    id: 'inc-138', ref: incidentRef(138),
    title: 'Impossible travel - executive account',
    severity: 'high', priority: 'P2', status: 'triage',
    assignee: 'Maya Chen', tags: ['auth_anomaly', 'executive'],
    alertIds: ['ALT-4124'],
    createdAt: NOW - 44 * HOUR, updatedAt: NOW - 20 * HOUR,
    timeline: [
      tl(NOW - 44 * HOUR, 'auto', 'Repeated Authentication Failure Investigation v4', 'Sign-in anomaly correlated with VPN geo data.'),
      tl(NOW - 43 * HOUR, 'note', 'Maya Chen', 'Travel itinerary confirms executive in Singapore; sign-in from Berlin is NOT the user. MFA challenge failed 3x.'),
    ],
    notes: [],
    tasks: [
      { id: uid('tsk'), title: 'Revoke active sessions & force re-auth', assignee: 'Maya Chen', due: NOW + 3 * HOUR, done: false },
    ],
    evidence: [ev('signin_geo.json', 'raw', 43.5, '{ "user": "a.admin", "geo_attempt": "DE", "geo_expected": "SG" }')],
    relatedIds: [],
  },
  {
    id: 'inc-137', ref: incidentRef(137),
    title: 'Data staging on file server',
    severity: 'medium', priority: 'P3', status: 'investigating',
    assignee: 'Derek Okafor', tags: ['dlp', 'staging'],
    alertIds: ['ALT-4110', 'ALT-4113', 'ALT-4119'],
    createdAt: NOW - 2.6 * DAY, updatedAt: NOW - 9 * HOUR,
    timeline: [
      tl(NOW - 2.6 * DAY, 'auto', 'Duplicate Alert Correlation v2', '3 DLP alerts deduplicated into single pattern - case opened.'),
      tl(NOW - 2 * DAY, 'note', 'Derek Okafor', 'Archive writes match quarterly finance export job. False positive candidate - confirming with Finance.'),
    ],
    notes: [],
    tasks: [
      { id: uid('tsk'), title: 'Confirm export job with Finance owner', assignee: 'Derek Okafor', due: NOW + 1 * DAY, done: false },
    ],
    evidence: [ev('dlp_hits.csv', 'file', 50, 'rule,path,user,size\n… 23 rows', '9 KB')],
    relatedIds: [],
  },
  {
    id: 'inc-136', ref: incidentRef(136),
    title: 'Tor exit node scanning DMZ',
    severity: 'low', priority: 'P4', status: 'closed',
    assignee: 'Derek Okafor', tags: ['recon', 'tor-exit'],
    alertIds: ['ALT-4101'],
    createdAt: NOW - 6 * DAY, updatedAt: NOW - 5 * DAY,
    timeline: [
      tl(NOW - 6 * DAY, 'auto', 'Suspicious IP Investigation v3', 'Single-source scan below triage threshold - auto-closed with IP watchlist entry.'),
      tl(NOW - 5 * DAY, 'status', 'Derek Okafor', 'Closed - monitoring in place.'),
    ],
    notes: [],
    tasks: [],
    evidence: [ev('scan_summary.txt', 'log_excerpt', 144, 'ports: 22,80,443,3389\nduration: 4m\ncount: 128 packets')],
    relatedIds: [],
  },
  {
    id: 'inc-135', ref: incidentRef(135),
    title: 'USB mass storage on production host',
    severity: 'medium', priority: 'P3', status: 'closed',
    assignee: 'Maya Chen', tags: ['policy', 'usb'],
    alertIds: ['ALT-4098'],
    createdAt: NOW - 8 * DAY, updatedAt: NOW - 7.5 * DAY,
    timeline: [
      tl(NOW - 8 * DAY, 'auto', 'Security Notification Delivery v1', 'Alert triaged automatically; device owner confirmed via CMDB.'),
      tl(NOW - 7.5 * DAY, 'status', 'Maya Chen', 'Closed - approved vendor maintenance USB. Policy exception filed.'),
    ],
    notes: [],
    tasks: [],
    evidence: [],
    relatedIds: [],
  },
]

export const INCIDENT_BY_ID = Object.fromEntries(INCIDENTS.map((i) => [i.id, i]))
