import { NOW, MIN, HOUR, mulberry32, uid } from '../lib/utils'
import type { Alert, Indicator, Severity } from './types'

const rnd = mulberry32(1337)

const SEV_CYCLE: Severity[] = ['critical', 'high', 'high', 'medium', 'medium', 'medium', 'low', 'low', 'info']

const SOURCES: Array<[string, Alert['sourceType']]> = [
  ['Wazuh SIEM', 'siem'], ['Wazuh SIEM', 'siem'], ['Splunk ES', 'siem'],
  ['CrowdStrike Falcon', 'edr'], ['SentinelOne', 'edr'], ['AbuseIPDB feed', 'tip'],
  ['HMAC webhook', 'webhook'], ['Manual', 'manual'], ['JSON import', 'import'],
]

const CATEGORIES: Array<[string, string]> = [
  ['intrusion', 'Repeated authentication failures'],
  ['auth_anomaly', 'Impossible travel sign-in'],
  ['malware', 'Suspicious binary execution'],
  ['malware', 'Ransomware precursor behavior'],
  ['phishing', 'Phishing email reported by user'],
  ['intrusion', 'C2 beaconing pattern detected'],
  ['policy', 'Data staged on file server'],
  ['intrusion', 'Port scan from internal host'],
  ['auth_anomaly', 'Privilege escalation attempt'],
  ['malware', 'Known-bad hash downloaded'],
  ['intrusion', 'SQL injection attempt blocked'],
  ['policy', 'USB mass storage attached'],
  ['vulnerability', 'New CVE affecting asset fleet'],
  ['intrusion', 'DNS tunneling suspicion'],
]

const HOSTS = ['WS-FIN-2041', 'SRV-DC01', 'SRV-EXCH02', 'VPN-GW-01', 'LT-ENG-117', 'DB-PROD-03', 'WS-HR-0087', 'SRV-FILE-01']
const IPS = ['185.220.101.45', '45.133.1.87', '91.240.118.222', '10.4.2.117', '10.4.8.63', '203.0.113.88', '198.51.100.24']
const DOMAINS = ['invoice-desk[.]top', 'cdn-metrics[.]com', 'secure-login-portal[.]xyz', 'docs-share[.]icu']
const USERS = ['j.weber', 'svc_backup', 'm.chen', 'finance_app', 'a.admin']
const LABEL_POOL = [['mitre:T1110'], ['mitre:T1071'], ['mitre:T1566'], ['c2'], ['ransomware-precursor'], ['tor-exit'], ['test-data'], ['authorized-lab']]

function mkIndicators(sev: Severity): Indicator[] {
  const out: Indicator[] = []
  const roll = rnd()
  if (roll < 0.45) {
    out.push({ id: uid('ind'), type: 'ip', value: IPS[Math.floor(rnd() * IPS.length)], confidence: sev === 'critical' ? 90 + Math.floor(rnd() * 10) : Math.floor(rnd() * 70) + 20, tlp: 'amber' })
  } else if (roll < 0.7) {
    out.push({ id: uid('ind'), type: 'domain', value: DOMAINS[Math.floor(rnd() * DOMAINS.length)], confidence: Math.floor(rnd() * 60) + 30, tlp: 'green' })
  } else if (roll < 0.85) {
    out.push({ id: uid('ind'), type: 'hash_sha256', value: Array.from({ length: 8 }, () => Math.floor(rnd() * 16).toString(16)).join('') + 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855'.slice(0, 56), confidence: Math.floor(rnd() * 50) + 40, tlp: 'amber' })
  } else {
    out.push({ id: uid('ind'), type: 'user', value: USERS[Math.floor(rnd() * USERS.length)], confidence: Math.floor(rnd() * 40) + 50, tlp: 'red' })
  }
  if (rnd() < 0.35) {
    out.push({ id: uid('ind'), type: rnd() < 0.5 ? 'url' : 'email', value: rnd() < 0.5 ? `https://${DOMAINS[Math.floor(rnd() * DOMAINS.length)]}/invoice` : `billing@${DOMAINS[Math.floor(rnd() * DOMAINS.length)]}`, confidence: Math.floor(rnd() * 50) + 30, tlp: 'green' })
  }
  return out
}

function mkDescription(cat: string, host: string, user: string, ip: string): string {
  const t: Record<string, string> = {
    intrusion: `Multiple failed authentication attempts followed by a successful sign-in on ${host} from ${ip}. Session activity is inconsistent with the account's baseline.`,
    auth_anomaly: `Sign-in for ${user} from two geographies within 14 minutes. Conditional access reported a new device fingerprint.`,
    malware: `EDR flagged a process writing to scheduled task locations on ${host}. Binary is unsigned and dropped from a temp directory.`,
    phishing: `User-reported message with credential-harvesting link impersonating the invoice portal. Header analysis shows spoofed display name.`,
    policy: `Large archive copied to removable media on ${host} outside business hours. DLP policy "exfil-lab" matched.`,
    vulnerability: `New advisory affects ${host}: CVSS 9.1, exploit observed in the wild. Patch available from vendor.`,
  }
  return t[cat] ?? `Synthetic security event generated from authorized lab data on ${host}.`
}

const N = 42

export const ALERTS: Alert[] = Array.from({ length: N }, (_, i) => {
  const sev = i < 3 ? 'critical' : SEV_CYCLE[Math.floor(rnd() * SEV_CYCLE.length)]
  const [category, title] = CATEGORIES[Math.floor(rnd() * CATEGORIES.length)]
  const [source, sourceType] = SOURCES[Math.floor(rnd() * SOURCES.length)]
  const host = HOSTS[Math.floor(rnd() * HOSTS.length)]
  const user = USERS[Math.floor(rnd() * USERS.length)]
  const ip = IPS[Math.floor(rnd() * IPS.length)]
  const receivedAt = NOW - Math.floor(rnd() * 70 * HOUR + i * 11 * MIN)
  const dup = i > 8 && rnd() < 0.18
  const status = dup ? 'duplicate' : sev === 'critical' ? 'escalated' : rnd() < 0.55 ? 'new' : rnd() < 0.8 ? 'assigned' : 'closed'
  return {
    id: `ALT-${4131 - i}`,
    dedupKey: `dk:${host}:${category}:${Math.floor(receivedAt / (6 * HOUR))}`,
    title,
    description: mkDescription(category, host, user, ip),
    severity: sev,
    confidence: Math.floor(rnd() * 45) + (sev === 'critical' ? 55 : 25),
    category,
    source,
    sourceType,
    sourceRef: `${source.slice(0, 3).toLowerCase()}-${Math.floor(rnd() * 900000) + 100000}`,
    receivedAt,
    sourceTs: receivedAt - Math.floor(rnd() * 5 * MIN),
    asset: { hostname: host, ip: `10.4.${Math.floor(rnd() * 9)}.${Math.floor(rnd() * 250)}`, os: rnd() < 0.5 ? 'Windows 11 23H2' : 'Ubuntu 22.04 LTS', owner: ['Finance', 'Engineering', 'IT Ops', 'HR'][Math.floor(rnd() * 4)] },
    indicators: mkIndicators(sev),
    evidence: [
      { id: uid('ev'), kind: 'raw', name: 'raw_event.json', size: '4.2 KB', capturedAt: receivedAt, preview: JSON.stringify({ event: category, host, src_ip: ip, user, severity: sev }, null, 2) },
      { id: uid('ev'), kind: 'log_excerpt', name: 'related_logs.txt', size: '1.1 KB', capturedAt: receivedAt + 2 * MIN, preview: `${new Date(receivedAt).toISOString()} auth 47x failure user=${user} src=${ip}\n${new Date(receivedAt + 60_000).toISOString()} auth success user=${user} src=${ip}` },
    ],
    correlationId: rnd() < 0.3 ? 'cor-8841' : undefined,
    status: status as Alert['status'],
    assignee: status === 'new' ? undefined : ['Maya Chen', 'Derek Okafor', 'Tristan Reyes'][Math.floor(rnd() * 3)],
    labels: LABEL_POOL[Math.floor(rnd() * LABEL_POOL.length)],
  }
})

export const ALERT_BY_ID = Object.fromEntries(ALERTS.map((a) => [a.id, a]))
