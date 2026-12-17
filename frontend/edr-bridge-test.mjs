// Phase A verification: EDR webhook -> SOAR ingest, using the exact wire
// format + signature scheme of the EDR's NotifyWebhooks (bare HMAC-SHA256 of
// the raw body in the X-Aegis-Signature header).
import crypto from 'crypto'
import { execSync } from 'child_process'
import { loadGateEnv } from './gate-env.mjs'

const { adminPassword } = loadGateEnv()

// The EDR webhook row is the single source of truth for the shared secret:
// this script reads it from the EDR's Postgres (docker exec) instead of
// rotating, so re-running never desyncs the two systems.
function readEdrWebhookSecret() {
  try {
    const out = execSync(
      `docker exec edr-postgres psql -U edr -d edr -t -A -c "SELECT secret FROM webhooks WHERE url LIKE '%8080%' AND kind='detections' LIMIT 1"`,
      { encoding: 'utf8' },
    ).trim()
    return out || null
  } catch {
    return null
  }
}

function syncEdrWebhookSecret(secret) {
  execSync(
    `docker exec edr-postgres psql -U edr -d edr -c "UPDATE webhooks SET secret='${secret}' WHERE url LIKE '%8080%' AND kind='detections'"`,
    { stdio: 'pipe' },
  )
}

const SOAR = 'http://localhost:8080/api/v1'
const results = []
const ok = (name, cond, detail = '') => {
  results.push({ name, pass: !!cond, detail })
  console.log((cond ? 'PASS' : 'FAIL') + '  ' + name + (detail ? '  — ' + detail : ''))
}

// 1. admin login
const login = await fetch(SOAR + '/auth/login', {
  method: 'POST', headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ email: 'admin@company.com', password: adminPassword }),
})
const loginBody = await login.json()
const token = loginBody.accessToken
ok('admin login', login.status === 200 && !!token)

const authed = (extra = {}) => ({ 'Content-Type': 'application/json', Authorization: 'Bearer ' + token, ...extra })

// 2. ensure the edr webhook source exists; keep the secret in sync with the
// EDR webhook row (never rotate here — see readEdrWebhookSecret above).
let list = await (await fetch(SOAR + '/ingest/sources', { headers: authed() })).json()
let edr = (list.items || []).find((s) => s.name === 'edr')
let secret = readEdrWebhookSecret()
if (!edr) {
  const created = await fetch(SOAR + '/ingest/sources', {
    method: 'POST', headers: authed(), body: JSON.stringify({ name: 'edr', description: 'Aegis EDR detections' }),
  })
  const body = await created.json()
  ok('create edr source', created.status === 201 && !!body.secret, 'secret ' + (body.secret || '').slice(0, 12) + '…')
  secret = body.secret
  if (secret) syncEdrWebhookSecret(secret)
} else {
  ok('edr source exists', true, 'secret sourced from the EDR webhook row')
}

// 3. build an EDR-shaped detection envelope (same as NotifyWebhooks sends)
const run = Date.now().toString(36) // unique per run so re-runs aren't deduped
const detection = (id, sev, host) => ({
  id, ruleId: 'rule-c2-beacon', endpointId: 'ep-' + host.toLowerCase(), hostname: host,
  sev, confidence: 88, status: 'open', title: 'C2 beacon detected',
  description: 'Periodic beaconing to known-bad infrastructure',
  evidence: { src_ip: '203.0.113.66', sha256: 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855', user: 'svc_backup' },
  mitre: 'T1071', ts: new Date().toISOString(), updatedAt: new Date().toISOString(),
})
const envelope = { kind: 'detections', at: new Date().toISOString(), data: [detection('det-' + run + '-1', 'high', 'LT-ENG-117'), detection('det-' + run + '-2', 'critical', 'SRV-FIN-02')] }
const body = JSON.stringify(envelope)

// 4. sign exactly like the EDR: HMAC-SHA256(secret, body), hex, X-Aegis-Signature
const sig = crypto.createHmac('sha256', secret).update(body).digest('hex')

const post = await fetch(SOAR + '/ingest/webhook/edr', {
  method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Aegis-Signature': sig }, body,
})
const postBody = await post.json()
ok('ingest accepts EDR signature', post.status === 202, JSON.stringify(postBody).slice(0, 140))
ok('batch produced 2 alerts', postBody.accepted === 2 && (postBody.alertIds || []).length === 2)

// 5. bad signature must be rejected
const bad = await fetch(SOAR + '/ingest/webhook/edr', {
  method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Aegis-Signature': 'deadbeef' }, body,
})
ok('bad signature rejected', bad.status === 401)

// 6. resend -> both deduplicated
const again = await fetch(SOAR + '/ingest/webhook/edr', {
  method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Aegis-Signature': sig }, body,
})
const againBody = await again.json()
ok('resend fully deduplicated', again.status === 202 && againBody.deduplicated === 2 && againBody.accepted === 0)

// 7. alerts are normalized correctly (severity, asset, mitre label, indicators)
const alerts = await (await fetch(SOAR + '/alerts?limit=5', { headers: authed() })).json()
const a1 = (alerts.items || []).find((a) => a.sourceRef === 'det-' + run + '-2')
ok('alert found by sourceRef', !!a1)
if (a1) {
  ok('severity mapped from sev', a1.severity === 'critical', a1.severity)
  ok('asset hostname mapped', a1.asset?.hostname === 'SRV-FIN-02', a1.asset?.hostname)
  ok('mitre label attached', (a1.labels || []).includes('T1071'), JSON.stringify(a1.labels))
  ok('title preserved', a1.title === 'C2 beacon detected', a1.title)
  const detail = await (await fetch(`${SOAR}/alerts/${a1.id}`, { headers: authed() })).json()
  const types = (detail.indicators || []).map((i) => i.type)
  ok('indicators extracted from evidence', types.includes('ip') && types.includes('hash_sha256') && types.includes('user'), JSON.stringify(types))
}

// 8. webhook source listing masks the secret
list = await (await fetch(SOAR + '/ingest/sources', { headers: authed() })).json()
edr = (list.items || []).find((s) => s.name === 'edr')
ok('list masks secret', !!edr && edr.secretMasked.length <= 13 && !edr.secretMasked.includes(secret.slice(12)), edr?.secretMasked)

const failed = results.filter((r) => !r.pass)
console.log('---- ' + (results.length - failed.length) + '/' + results.length + ' passed ----')
process.exit(failed.length ? 1 : 0)
