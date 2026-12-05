// Builder workflow graph templates. Plain objects converted to React Flow
// state by the builder page.

export interface GraphNodeSeed {
  id: string
  kind: string
  label: string
  position: { x: number; y: number }
  config: Record<string, unknown>
}

export interface GraphEdgeSeed {
  id: string
  source: string
  target: string
  sourceHandle?: string
}

export interface GraphSeed {
  nodes: GraphNodeSeed[]
  edges: GraphEdgeSeed[]
}

const suspiciousIp: GraphSeed = {
  nodes: [
    { id: 'webhook', kind: 'trigger.webhook', label: 'Ingest alert', position: { x: 40, y: 300 },
      config: { path: '/ingest/suspicious-ip', method: 'POST', signature: 'HMAC-SHA256 (required)' } },
    { id: 'abuseipdb', kind: 'intel.abuseipdb', label: 'AbuseIPDB', position: { x: 320, y: 120 },
      config: { ip: '{{ nodes.webhook.payload.indicators[0].value }}', max_age: '12h' } },
    { id: 'virustotal', kind: 'intel.virustotal', label: 'VirusTotal', position: { x: 320, y: 300 },
      config: { indicator: '{{ nodes.webhook.payload.indicators[0].value }}', type: 'ip' } },
    { id: 'otx', kind: 'intel.otx', label: 'AlienVault OTX', position: { x: 320, y: 480 },
      config: { indicator: '{{ nodes.webhook.payload.indicators[0].value }}' } },
    { id: 'threshold', kind: 'condition.threshold', label: 'Abuse score check', position: { x: 640, y: 300 },
      config: { value: '{{ nodes.abuseipdb.score }}', op: '>=', threshold: 70 } },
    { id: 'incident', kind: 'incident.create', label: 'Create incident', position: { x: 960, y: 120 },
      config: { title: 'Malicious IP activity - {{ nodes.webhook.payload.indicators[0].value }}', severity: 'high', priority: 'P2', assignee: 'unassigned' } },
    { id: 'approval', kind: 'approval.gate', label: 'Approve firewall block', position: { x: 1240, y: 120 },
      config: { roles: ['approver', 'admin'], ttl_hours: 4, escalate: 'admin', on_expire: 'timeout execution' } },
    { id: 'block', kind: 'response.block_ip', label: 'Block IP', position: { x: 1540, y: 40 },
      config: { ip: '{{ nodes.webhook.payload.indicators[0].value }}', device: 'pfSense HQ', ttl: '24h' } },
    { id: 'slack', kind: 'notify.slack', label: 'Notify SOC', position: { x: 1540, y: 200 },
      config: { channel: '#soc-alerts', message: ':rotating_light: Malicious IP {{ nodes.webhook.payload.indicators[0].value }} blocked after approval. Score {{ nodes.abuseipdb.score }}/100.' } },
    { id: 'log', kind: 'util.log', label: 'Log benign verdict', position: { x: 960, y: 480 },
      config: { level: 'info', message: 'IP {{ nodes.webhook.payload.indicators[0].value }} below triage threshold ({{ nodes.abuseipdb.score }}/100)' } },
    { id: 'inapp', kind: 'notify.in_app', label: 'Notify assignee', position: { x: 1240, y: 480 },
      config: { roles: ['analyst'], message: 'Low-confidence IP auto-closed - {{ nodes.webhook.payload.indicators[0].value }}' } },
  ],
  edges: [
    { id: 'e1', source: 'webhook', target: 'abuseipdb' },
    { id: 'e2', source: 'webhook', target: 'virustotal' },
    { id: 'e3', source: 'webhook', target: 'otx' },
    { id: 'e4', source: 'abuseipdb', target: 'threshold' },
    { id: 'e5', source: 'virustotal', target: 'threshold' },
    { id: 'e6', source: 'otx', target: 'threshold' },
    { id: 'e7', source: 'threshold', target: 'incident', sourceHandle: 'true' },
    { id: 'e8', source: 'threshold', target: 'log', sourceHandle: 'false' },
    { id: 'e9', source: 'incident', target: 'approval' },
    { id: 'e10', source: 'approval', target: 'block' },
    { id: 'e11', source: 'approval', target: 'slack' },
    { id: 'e12', source: 'log', target: 'inapp' },
  ],
}

const phishing: GraphSeed = {
  nodes: [
    { id: 'alert', kind: 'trigger.alert', label: 'Phishing alert', position: { x: 40, y: 260 },
      config: { severity: 'medium', category: 'phishing' } },
    { id: 'extract', kind: 'transform.extract', label: 'Extract URLs', position: { x: 320, y: 260 },
      config: { path: 'alert.indicators[type=url]' } },
    { id: 'vt', kind: 'intel.virustotal', label: 'VirusTotal URL scan', position: { x: 600, y: 160 },
      config: { indicator: '{{ nodes.extract.value }}', type: 'url' } },
    { id: 'threatfox', kind: 'intel.threatfox', label: 'ThreatFox', position: { x: 600, y: 360 },
      config: { indicator: '{{ nodes.extract.value }}' } },
    { id: 'cond', kind: 'condition.if', label: 'Malicious?', position: { x: 880, y: 260 },
      config: { expression: '{{ nodes.vt.detections }} >= 3 || {{ nodes.threatfox.iocs }} > 0' } },
    { id: 'incident', kind: 'incident.create', label: 'Create case', position: { x: 1160, y: 120 },
      config: { title: 'Phishing campaign - {{ nodes.alert.alert.title }}', severity: 'high', priority: 'P2', assignee: 'Derek Okafor' } },
    { id: 'task', kind: 'incident.task', label: 'Assign review', position: { x: 1440, y: 120 },
      config: { title: 'Review phishing evidence & purge mailbox copies', assignee: 'Derek Okafor', due_hours: 8 } },
    { id: 'close', kind: 'util.log', label: 'Log benign', position: { x: 1160, y: 400 },
      config: { level: 'info', message: 'URLs in test message rated benign - authorized lab sample' } },
  ],
  edges: [
    { id: 'p1', source: 'alert', target: 'extract' },
    { id: 'p2', source: 'extract', target: 'vt' },
    { id: 'p3', source: 'extract', target: 'threatfox' },
    { id: 'p4', source: 'vt', target: 'cond' },
    { id: 'p5', source: 'threatfox', target: 'cond' },
    { id: 'p6', source: 'cond', target: 'incident', sourceHandle: 'true' },
    { id: 'p7', source: 'incident', target: 'task' },
    { id: 'p8', source: 'cond', target: 'close', sourceHandle: 'false' },
  ],
}

export const GRAPH_TEMPLATES: Record<string, GraphSeed> = {
  'pb-suspicious-ip': suspiciousIp,
  'pb-phishing': phishing,
}

export const DEFAULT_GRAPH = suspiciousIp
