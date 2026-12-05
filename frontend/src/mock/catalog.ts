import {
  Webhook, Play, Clock, Siren, PlugZap, Search, Monitor, HardDrive, Inbox, Globe,
  FileJson, Bug, Radar, Crosshair, Target, Database, Layers, GitBranch, Gauge,
  SlidersHorizontal, ListFilter, Shuffle, Merge, Braces, CodeXml, Copy, FolderPlus,
  Pencil, StickyNote, Link2, ListTodo, Hash, MessageSquare, Mail, Bell, Send,
  UserCheck, ShieldOff, Ban, UserX, FileWarning, Lock, Timer, Terminal, Variable,
  type LucideIcon,
} from 'lucide-react'
import type { NodeCategory } from './types'

// ---- Node categories --------------------------------------------------------

export interface CategoryMeta {
  label: string
  chip: string
  dot: string
}

export const CATEGORIES: Record<NodeCategory, CategoryMeta> = {
  trigger:   { label: 'Triggers',              chip: 'bg-violet-500/15 text-violet-600 dark:text-violet-300 border-violet-500/30', dot: 'bg-violet-500' },
  collection:{ label: 'Data collection',       chip: 'bg-sky-500/15 text-sky-600 dark:text-sky-300 border-sky-500/30', dot: 'bg-sky-500' },
  intel:     { label: 'Threat intelligence',   chip: 'bg-teal-500/15 text-teal-600 dark:text-teal-300 border-teal-500/30', dot: 'bg-teal-500' },
  condition: { label: 'Conditions',            chip: 'bg-amber-500/15 text-amber-600 dark:text-amber-300 border-amber-500/30', dot: 'bg-amber-500' },
  transform: { label: 'Transformation',        chip: 'bg-slate-500/15 text-slate-600 dark:text-slate-300 border-slate-500/30', dot: 'bg-slate-400' },
  incident:  { label: 'Incident management',   chip: 'bg-rose-500/15 text-rose-600 dark:text-rose-300 border-rose-500/30', dot: 'bg-rose-500' },
  notify:    { label: 'Notifications',         chip: 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-300 border-emerald-500/30', dot: 'bg-emerald-500' },
  approval:  { label: 'Human approvals',       chip: 'bg-orange-500/15 text-orange-600 dark:text-orange-300 border-orange-500/30', dot: 'bg-orange-500' },
  response:  { label: 'Simulated response',    chip: 'bg-red-500/15 text-red-600 dark:text-red-300 border-red-500/30', dot: 'bg-red-500' },
  utility:   { label: 'Utility',               chip: 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 border-indigo-500/30', dot: 'bg-indigo-500' },
}

export const CATEGORY_ORDER: NodeCategory[] = [
  'trigger', 'collection', 'intel', 'condition', 'transform',
  'incident', 'notify', 'approval', 'response', 'utility',
]

// ---- Node field definitions --------------------------------------------------

export interface FieldDef {
  key: string
  label: string
  type: 'text' | 'number' | 'select' | 'textarea' | 'tags' | 'expression'
  options?: string[]
  placeholder?: string
  required?: boolean
  default?: string | number | string[]
  hint?: string
}

export interface NodeDef {
  kind: string
  label: string
  category: NodeCategory
  desc: string
  icon: LucideIcon
  inputs: 0 | 1
  outputs: 0 | 1 | 2
  outputKeys: string[]
  fields: FieldDef[]
}

export const NODE_CATALOG: NodeDef[] = [
  // ---- Triggers ----
  { kind: 'trigger.webhook', label: 'Webhook', category: 'trigger', icon: Webhook,
    desc: 'Authenticated HMAC webhook ingestion', inputs: 0, outputs: 1, outputKeys: ['payload'],
    fields: [
      { key: 'path', label: 'Endpoint path', type: 'text', required: true, default: '/ingest/suspicious-ip' },
      { key: 'method', label: 'Method', type: 'select', options: ['POST'], default: 'POST' },
      { key: 'signature', label: 'Signature verification', type: 'select', options: ['HMAC-SHA256 (required)', 'Disabled'], default: 'HMAC-SHA256 (required)' },
    ] },
  { kind: 'trigger.manual', label: 'Manual run', category: 'trigger', icon: Play,
    desc: 'Started by an analyst from the UI', inputs: 0, outputs: 1, outputKeys: ['input'],
    fields: [
      { key: 'input', label: 'Input template', type: 'textarea', default: '{\n  "alert_id": "{{ alert.id }}"\n}' },
    ] },
  { kind: 'trigger.schedule', label: 'Schedule', category: 'trigger', icon: Clock,
    desc: 'Cron-based scheduled start', inputs: 0, outputs: 1, outputKeys: ['now'],
    fields: [
      { key: 'cron', label: 'Cron expression', type: 'text', required: true, default: '*/15 * * * *' },
      { key: 'tz', label: 'Timezone', type: 'select', options: ['UTC', 'Europe/Berlin', 'America/New_York'], default: 'UTC' },
    ] },
  { kind: 'trigger.alert', label: 'Alert created', category: 'trigger', icon: Siren,
    desc: 'Fires when a normalized alert matches', inputs: 0, outputs: 1, outputKeys: ['alert'],
    fields: [
      { key: 'severity', label: 'Minimum severity', type: 'select', options: ['info', 'low', 'medium', 'high', 'critical'], default: 'medium' },
      { key: 'category', label: 'Category filter', type: 'text', placeholder: 'any' },
    ] },
  { kind: 'trigger.event', label: 'Integration event', category: 'trigger', icon: PlugZap,
    desc: 'Event pushed by a connected system', inputs: 0, outputs: 1, outputKeys: ['event'],
    fields: [
      { key: 'integration', label: 'Integration', type: 'select', options: ['Wazuh SIEM', 'CrowdStrike Falcon', 'MISP', 'Jira'], default: 'Wazuh SIEM' },
      { key: 'event', label: 'Event type', type: 'text', default: 'alert.new' },
    ] },

  // ---- Data collection ----
  { kind: 'collect.siem_search', label: 'SIEM search', category: 'collection', icon: Search,
    desc: 'Query a connected SIEM', inputs: 1, outputs: 1, outputKeys: ['results', 'count'],
    fields: [
      { key: 'query', label: 'Query', type: 'textarea', required: true, default: 'source_ip:{{ nodes.webhook.payload.src_ip }} | last 24h' },
      { key: 'timerange', label: 'Time range', type: 'select', options: ['1h', '24h', '7d', '30d'], default: '24h' },
      { key: 'max_results', label: 'Max results', type: 'number', default: 100 },
    ] },
  { kind: 'collect.edr_alerts', label: 'EDR: fetch alerts', category: 'collection', icon: Monitor,
    desc: 'Pull endpoint detections', inputs: 1, outputs: 1, outputKeys: ['alerts'],
    fields: [
      { key: 'integration', label: 'EDR integration', type: 'select', options: ['CrowdStrike Falcon', 'SentinelOne'], default: 'CrowdStrike Falcon' },
      { key: 'asset', label: 'Asset filter', type: 'expression', placeholder: '{{ nodes.trigger.alert.asset.hostname }}' },
      { key: 'status', label: 'Detection status', type: 'select', options: ['active', 'contained', 'any'], default: 'active' },
    ] },
  { kind: 'collect.asset_details', label: 'Get asset details', category: 'collection', icon: HardDrive,
    desc: 'CMDB / asset inventory lookup', inputs: 1, outputs: 1, outputKeys: ['asset'],
    fields: [
      { key: 'hostname', label: 'Hostname', type: 'expression', placeholder: '{{ nodes.trigger.alert.asset.hostname }}', required: true },
    ] },
  { kind: 'collect.alert_fetch', label: 'Fetch alert', category: 'collection', icon: Inbox,
    desc: 'Load a full alert by ID', inputs: 1, outputs: 1, outputKeys: ['alert'],
    fields: [
      { key: 'alert_id', label: 'Alert ID', type: 'expression', required: true, placeholder: '{{ nodes.trigger.input.alert_id }}' },
    ] },
  { kind: 'collect.http', label: 'HTTP request', category: 'collection', icon: Globe,
    desc: 'Call an allowlisted API endpoint', inputs: 1, outputs: 1, outputKeys: ['body', 'status'],
    fields: [
      { key: 'url', label: 'URL (allowlisted domains only)', type: 'text', required: true, placeholder: 'https://internal-api.corp/v1/...' },
      { key: 'method', label: 'Method', type: 'select', options: ['GET', 'POST'], default: 'GET' },
      { key: 'timeout', label: 'Timeout (s)', type: 'number', default: 10 },
      { key: 'note', label: 'SSRF guard', type: 'text', default: 'Egress allowlist enforced · private ranges blocked' },
    ] },
  { kind: 'collect.json_import', label: 'JSON import', category: 'collection', icon: FileJson,
    desc: 'Inline or file-based event import', inputs: 0, outputs: 1, outputKeys: ['events'],
    fields: [
      { key: 'payload', label: 'JSON payload', type: 'textarea', default: '[\n  { "event": "auth_failure", "user": "svc_backup" }\n]' },
    ] },

  // ---- Threat intelligence ----
  { kind: 'intel.abuseipdb', label: 'AbuseIPDB lookup', category: 'intel', icon: Globe,
    desc: 'IP reputation & abuse confidence', inputs: 1, outputs: 1, outputKeys: ['score', 'reports', 'verdict'],
    fields: [
      { key: 'ip', label: 'IP address', type: 'expression', required: true, placeholder: '{{ nodes.trigger.alert.indicators[0].value }}' },
      { key: 'max_age', label: 'Cache max age', type: 'select', options: ['1h', '12h', '24h'], default: '12h' },
    ] },
  { kind: 'intel.virustotal', label: 'VirusTotal lookup', category: 'intel', icon: Bug,
    desc: 'File hash / URL reputation', inputs: 1, outputs: 1, outputKeys: ['detections', 'ratio', 'verdict'],
    fields: [
      { key: 'indicator', label: 'Indicator', type: 'expression', required: true, placeholder: '{{ hash }}' },
      { key: 'type', label: 'Indicator type', type: 'select', options: ['hash_sha256', 'url', 'domain', 'ip'], default: 'hash_sha256' },
    ] },
  { kind: 'intel.otx', label: 'AlienVault OTX', category: 'intel', icon: Radar,
    desc: 'Pulse & indicator lookup', inputs: 1, outputs: 1, outputKeys: ['pulses', 'verdict'],
    fields: [
      { key: 'indicator', label: 'Indicator', type: 'expression', required: true, placeholder: '{{ ip }}' },
    ] },
  { kind: 'intel.threatfox', label: 'ThreatFox lookup', category: 'intel', icon: Crosshair,
    desc: 'IOC database search', inputs: 1, outputs: 1, outputKeys: ['iocs', 'verdict'],
    fields: [
      { key: 'indicator', label: 'Indicator', type: 'expression', required: true, placeholder: '{{ domain }}' },
      { key: 'malware', label: 'Malware filter', type: 'text', placeholder: 'any' },
    ] },
  { kind: 'intel.mitre', label: 'MITRE ATT&CK', category: 'intel', icon: Target,
    desc: 'Map technique to tactic & reference', inputs: 1, outputs: 1, outputKeys: ['technique', 'tactic', 'reference'],
    fields: [
      { key: 'technique', label: 'Technique ID', type: 'expression', required: true, placeholder: 'T1110' },
    ] },
  { kind: 'intel.misp', label: 'MISP lookup', category: 'intel', icon: Database,
    desc: 'Search internal threat platform', inputs: 1, outputs: 1, outputKeys: ['events', 'verdict'],
    fields: [
      { key: 'indicator', label: 'Indicator', type: 'expression', required: true, placeholder: '{{ value }}' },
      { key: 'includePulses', label: 'Include sightings', type: 'select', options: ['yes', 'no'], default: 'yes' },
    ] },
  { kind: 'intel.batch', label: 'Batch enrichment', category: 'intel', icon: Layers,
    desc: 'Enrich a list of indicators across providers', inputs: 1, outputs: 1, outputKeys: ['enriched'],
    fields: [
      { key: 'indicators', label: 'Indicator list', type: 'expression', required: true, placeholder: '{{ nodes.trigger.alert.indicators }}' },
      { key: 'providers', label: 'Providers', type: 'tags', default: ['abuseipdb', 'virustotal', 'otx'] },
      { key: 'min_confidence', label: 'Min confidence', type: 'number', default: 50 },
    ] },

  // ---- Conditions ----
  { kind: 'condition.if', label: 'Condition', category: 'condition', icon: GitBranch,
    desc: 'Branch on an expression', inputs: 1, outputs: 2, outputKeys: ['true', 'false'],
    fields: [
      { key: 'expression', label: 'Expression (true branch)', type: 'expression', required: true,
        default: '{{ nodes.intel.abuseipdb.score }} >= 70', hint: 'Safe evaluator - context references only, no code execution' },
    ] },
  { kind: 'condition.severity_gte', label: 'Severity ≥', category: 'condition', icon: Gauge,
    desc: 'Branch on alert severity', inputs: 1, outputs: 2, outputKeys: ['true', 'false'],
    fields: [
      { key: 'severity', label: 'Minimum severity', type: 'select', options: ['low', 'medium', 'high', 'critical'], default: 'high' },
    ] },
  { kind: 'condition.threshold', label: 'Score threshold', category: 'condition', icon: SlidersHorizontal,
    desc: 'Compare a value against a threshold', inputs: 1, outputs: 2, outputKeys: ['true', 'false'],
    fields: [
      { key: 'value', label: 'Value', type: 'expression', required: true, placeholder: '{{ score }}' },
      { key: 'op', label: 'Operator', type: 'select', options: ['>=', '>', '<=', '<', '=='], default: '>=' },
      { key: 'threshold', label: 'Threshold', type: 'number', default: 70 },
    ] },
  { kind: 'condition.filter', label: 'Filter list', category: 'condition', icon: ListFilter,
    desc: 'Keep matching items only', inputs: 1, outputs: 1, outputKeys: ['filtered'],
    fields: [
      { key: 'input', label: 'List', type: 'expression', required: true },
      { key: 'where', label: 'Where', type: 'expression', default: 'item.confidence >= 50' },
    ] },

  // ---- Transformation ----
  { kind: 'transform.map', label: 'Map fields', category: 'transform', icon: Shuffle,
    desc: 'Reshape JSON with a template', inputs: 1, outputs: 1, outputKeys: ['mapped'],
    fields: [
      { key: 'template', label: 'Template', type: 'textarea', default: '{\n  "ip": "{{ ip }}",\n  "score": {{ score }}\n}' },
    ] },
  { kind: 'transform.merge', label: 'Merge inputs', category: 'transform', icon: Merge,
    desc: 'Combine parallel branch results', inputs: 1, outputs: 1, outputKeys: ['merged'],
    fields: [
      { key: 'strategy', label: 'Strategy', type: 'select', options: ['deep merge', 'shallow', 'array concat'], default: 'deep merge' },
    ] },
  { kind: 'transform.extract', label: 'Extract value', category: 'transform', icon: Braces,
    desc: 'Pull a nested value out', inputs: 1, outputs: 1, outputKeys: ['value'],
    fields: [
      { key: 'path', label: 'Path', type: 'text', required: true, default: 'results[0].abuse_confidence_score' },
    ] },
  { kind: 'transform.build_json', label: 'Build JSON', category: 'transform', icon: CodeXml,
    desc: 'Compose a payload from context', inputs: 1, outputs: 1, outputKeys: ['json'],
    fields: [
      { key: 'template', label: 'Template', type: 'textarea', default: '{ "text": "Suspicious IP {{ ip }} - score {{ score }}" }' },
    ] },
  { kind: 'transform.dedupe', label: 'Dedupe events', category: 'transform', icon: Copy,
    desc: 'Remove duplicate list entries', inputs: 1, outputs: 1, outputKeys: ['unique'],
    fields: [
      { key: 'key', label: 'Dedup key path', type: 'text', default: 'indicator.value' },
    ] },

  // ---- Incident management ----
  { kind: 'incident.create', label: 'Create incident', category: 'incident', icon: FolderPlus,
    desc: 'Open a new investigation case', inputs: 1, outputs: 1, outputKeys: ['incident'],
    fields: [
      { key: 'title', label: 'Title', type: 'expression', required: true, default: 'Suspicious IP activity - {{ ip }}' },
      { key: 'severity', label: 'Severity', type: 'select', options: ['critical', 'high', 'medium', 'low', 'info'], default: 'high' },
      { key: 'priority', label: 'Priority', type: 'select', options: ['P1', 'P2', 'P3', 'P4'], default: 'P2' },
      { key: 'assignee', label: 'Assign to', type: 'select', options: ['unassigned', 'Maya Chen', 'Derek Okafor', 'Tristan Reyes'], default: 'unassigned' },
    ] },
  { kind: 'incident.update', label: 'Update incident', category: 'incident', icon: Pencil,
    desc: 'Change status / add context', inputs: 1, outputs: 1, outputKeys: ['incident'],
    fields: [
      { key: 'incident', label: 'Incident', type: 'expression', required: true, placeholder: '{{ nodes.incident.create.incident.id }}' },
      { key: 'status', label: 'Status', type: 'select', options: ['triage', 'investigating', 'contained', 'eradicated', 'recovered', 'closed'], default: 'investigating' },
    ] },
  { kind: 'incident.add_note', label: 'Add note', category: 'incident', icon: StickyNote,
    desc: 'Append an investigation note', inputs: 1, outputs: 1, outputKeys: ['note'],
    fields: [
      { key: 'incident', label: 'Incident', type: 'expression', required: true },
      { key: 'body', label: 'Note', type: 'textarea', required: true, default: 'Automated enrichment complete - see execution log.' },
    ] },
  { kind: 'incident.link_alerts', label: 'Link alerts', category: 'incident', icon: Link2,
    desc: 'Attach correlated alerts', inputs: 1, outputs: 1, outputKeys: ['linked'],
    fields: [
      { key: 'incident', label: 'Incident', type: 'expression', required: true },
      { key: 'alert_ids', label: 'Alert IDs', type: 'expression', required: true, placeholder: '{{ correlated.ids }}' },
    ] },
  { kind: 'incident.task', label: 'Create task', category: 'incident', icon: ListTodo,
    desc: 'Assign an analyst task', inputs: 1, outputs: 1, outputKeys: ['task'],
    fields: [
      { key: 'title', label: 'Task', type: 'text', required: true, default: 'Review containment evidence' },
      { key: 'assignee', label: 'Assignee', type: 'select', options: ['Maya Chen', 'Derek Okafor', 'Tristan Reyes'], default: 'Maya Chen' },
      { key: 'due_hours', label: 'Due in (hours)', type: 'number', default: 24 },
    ] },

  // ---- Notifications ----
  { kind: 'notify.slack', label: 'Slack message', category: 'notify', icon: Hash,
    desc: 'Post to a Slack channel', inputs: 1, outputs: 1, outputKeys: ['delivered'],
    fields: [
      { key: 'channel', label: 'Channel', type: 'text', required: true, default: '#soc-alerts' },
      { key: 'message', label: 'Message', type: 'textarea', required: true, default: ':rotating_light: {{ title }} - severity {{ severity }}' },
    ] },
  { kind: 'notify.teams', label: 'Teams message', category: 'notify', icon: MessageSquare,
    desc: 'Post to a Teams channel', inputs: 1, outputs: 1, outputKeys: ['delivered'],
    fields: [
      { key: 'webhook', label: 'Connector URL', type: 'text', required: true, placeholder: 'https://outlook.office.com/webhook/…' },
      { key: 'message', label: 'Message', type: 'textarea', default: '{{ title }} ({{ severity }})' },
    ] },
  { kind: 'notify.email', label: 'Send email', category: 'notify', icon: Mail,
    desc: 'Email analysts / stakeholders', inputs: 1, outputs: 1, outputKeys: ['delivered'],
    fields: [
      { key: 'to', label: 'To', type: 'text', required: true, default: 'soc@company.com' },
      { key: 'subject', label: 'Subject', type: 'text', default: '[SOAR] {{ title }}' },
      { key: 'body', label: 'Body', type: 'textarea', default: 'An automated playbook generated this report.\n\n{{ summary }}' },
    ] },
  { kind: 'notify.in_app', label: 'In-app notification', category: 'notify', icon: Bell,
    desc: 'Notify platform users', inputs: 1, outputs: 1, outputKeys: ['delivered'],
    fields: [
      { key: 'roles', label: 'Target roles', type: 'tags', default: ['analyst', 'approver'] },
      { key: 'message', label: 'Message', type: 'textarea', default: '{{ title }}' },
    ] },
  { kind: 'notify.webhook', label: 'Outbound webhook', category: 'notify', icon: Send,
    desc: 'Call an allowlisted destination', inputs: 1, outputs: 1, outputKeys: ['status'],
    fields: [
      { key: 'url', label: 'URL', type: 'text', required: true, placeholder: 'https://hooks.example.com/...' },
      { key: 'secret', label: 'Signing secret ref', type: 'text', default: 'vault:cred_webhook_out_01' },
    ] },

  // ---- Approvals ----
  { kind: 'approval.gate', label: 'Approval gate', category: 'approval', icon: UserCheck,
    desc: 'Pause until an authorized analyst decides', inputs: 1, outputs: 1, outputKeys: ['decision'],
    fields: [
      { key: 'roles', label: 'Approver roles', type: 'tags', default: ['approver', 'admin'] },
      { key: 'ttl_hours', label: 'Expire after (hours)', type: 'number', default: 4 },
      { key: 'escalate', label: 'Escalate to', type: 'select', options: ['admin', 'CISO', 'none'], default: 'admin' },
      { key: 'on_expire', label: 'On expiry', type: 'select', options: ['timeout execution', 'continue rejection branch'], default: 'timeout execution' },
    ] },

  // ---- Simulated response ----
  { kind: 'response.block_ip', label: 'Block IP (simulated)', category: 'response', icon: Ban,
    desc: 'Firewall deny - SIMULATION ONLY', inputs: 1, outputs: 1, outputKeys: ['action'],
    fields: [
      { key: 'ip', label: 'IP', type: 'expression', required: true, placeholder: '{{ ip }}' },
      { key: 'device', label: 'Firewall', type: 'select', options: ['pfSense HQ', 'FortiGate DC-1'], default: 'pfSense HQ' },
      { key: 'ttl', label: 'Rule TTL', type: 'select', options: ['1h', '24h', '7d', 'permanent'], default: '24h' },
    ] },
  { kind: 'response.isolate_host', label: 'Isolate host (simulated)', category: 'response', icon: ShieldOff,
    desc: 'Network containment - SIMULATION ONLY', inputs: 1, outputs: 1, outputKeys: ['action'],
    fields: [
      { key: 'asset', label: 'Asset', type: 'expression', required: true, placeholder: '{{ hostname }}' },
      { key: 'edr', label: 'EDR', type: 'select', options: ['CrowdStrike Falcon', 'SentinelOne'], default: 'CrowdStrike Falcon' },
    ] },
  { kind: 'response.disable_account', label: 'Disable account (simulated)', category: 'response', icon: UserX,
    desc: 'IdP account control - SIMULATION ONLY', inputs: 1, outputs: 1, outputKeys: ['action'],
    fields: [
      { key: 'account', label: 'Account', type: 'expression', required: true, placeholder: '{{ user }}' },
      { key: 'idp', label: 'Identity provider', type: 'select', options: ['Entra ID', 'Okta'], default: 'Entra ID' },
    ] },
  { kind: 'response.quarantine_file', label: 'Quarantine file (simulated)', category: 'response', icon: FileWarning,
    desc: 'File remediation - SIMULATION ONLY', inputs: 1, outputs: 1, outputKeys: ['action'],
    fields: [
      { key: 'hash', label: 'SHA-256', type: 'expression', required: true },
      { key: 'host', label: 'Host', type: 'expression', required: true },
    ] },
  { kind: 'response.block_domain', label: 'Block domain (simulated)', category: 'response', icon: Lock,
    desc: 'DNS sinkhole - SIMULATION ONLY', inputs: 1, outputs: 1, outputKeys: ['action'],
    fields: [
      { key: 'domain', label: 'Domain', type: 'expression', required: true },
      { key: 'resolver', label: 'Resolver', type: 'text', default: 'dns-corp-01' },
    ] },

  // ---- Utility ----
  { kind: 'util.delay', label: 'Delay', category: 'utility', icon: Timer,
    desc: 'Wait before continuing', inputs: 1, outputs: 1, outputKeys: [],
    fields: [
      { key: 'seconds', label: 'Seconds', type: 'number', default: 30 },
    ] },
  { kind: 'util.log', label: 'Log entry', category: 'utility', icon: Terminal,
    desc: 'Write to execution log', inputs: 1, outputs: 1, outputKeys: [],
    fields: [
      { key: 'level', label: 'Level', type: 'select', options: ['debug', 'info', 'warn', 'error'], default: 'info' },
      { key: 'message', label: 'Message', type: 'expression', default: '{{ nodes.trigger.alert.title }} - below triage threshold' },
    ] },
  { kind: 'util.set_var', label: 'Set variable', category: 'utility', icon: Variable,
    desc: 'Store a value in run context', inputs: 1, outputs: 1, outputKeys: ['value'],
    fields: [
      { key: 'name', label: 'Variable name', type: 'text', required: true, default: 'verdict' },
      { key: 'value', label: 'Value', type: 'expression', required: true },
    ] },
]

export const NODE_MAP: Record<string, NodeDef> = Object.fromEntries(
  NODE_CATALOG.map((d) => [d.kind, d]),
)

/** Short config summary lines rendered on the canvas node body. */
export function summaryLines(def: NodeDef, cfg: Record<string, unknown>): string[] {
  const out: string[] = []
  for (const f of def.fields) {
    const v = cfg[f.key]
    if (v === undefined || v === '' || (Array.isArray(v) && v.length === 0)) continue
    if (f.key === 'note' || f.key === 'signature') continue
    if (f.type === 'textarea') {
      const s = String(v).replace(/\s+/g, ' ').trim()
      out.push(s.length > 64 ? s.slice(0, 61) + '…' : s)
    } else if (Array.isArray(v)) {
      out.push(v.join(', '))
    } else {
      out.push(`${f.label.toLowerCase()}: ${String(v).slice(0, 48)}`)
    }
    if (out.length >= 3) break
  }
  return out
}

export function defaultConfig(def: NodeDef): Record<string, unknown> {
  const cfg: Record<string, unknown> = {}
  for (const f of def.fields) {
    if (f.default !== undefined) cfg[f.key] = f.default
  }
  return cfg
}
