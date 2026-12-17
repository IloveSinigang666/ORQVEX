// Phase B + C verification: aegis-edr connector, config surface, nodes,
// seeded playbook, and a full fixture-mode playbook run against a real alert.
import { loadGateEnv } from './gate-env.mjs'

const { adminPassword } = loadGateEnv()
const SOAR = 'http://localhost:8080/api/v1'
const results = []
const ok = (name, cond, detail = '') => {
  results.push({ name, pass: !!cond, detail })
  console.log((cond ? 'PASS' : 'FAIL') + '  ' + name + (detail ? '  — ' + detail : ''))
}

const login = await (await fetch(SOAR + '/auth/login', {
  method: 'POST', headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ email: 'admin@company.com', password: adminPassword }),
})).json()
const token = login.accessToken
const H = { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token }

// 1. aegis-edr integration row exists
const ints = await (await fetch(SOAR + '/integrations', { headers: H })).json()
const aegis = (ints.items || []).find((i) => i.key === 'aegis-edr')
ok('aegis-edr integration listed', !!aegis && aegis.category === 'edr')

// 2. health test (fixture)
const test = await (await fetch(SOAR + '/integrations/aegis-edr/test', { method: 'POST', headers: H, body: '{}' })).json()
ok('integration health test', test.status === 'healthy', `status=${test.status} ${test.latencyMs}ms`)

// 3. base URL + credential persist via PATCH
await fetch(SOAR + '/integrations/aegis-edr', {
  method: 'PATCH', headers: H,
  body: JSON.stringify({ baseUrl: 'http://127.0.0.1:8081' }),
})
const ints2 = await (await fetch(SOAR + '/integrations', { headers: H })).json()
const aegis2 = (ints2.items || []).find((i) => i.key === 'aegis-edr')
ok('base URL persisted', aegis2?.baseUrl === 'http://127.0.0.1:8081', aegis2?.baseUrl)

// 4. vault credential + link (name is unique — reuse on re-runs)
let cred = await fetch(SOAR + '/credentials', {
  method: 'POST', headers: H,
  body: JSON.stringify({ name: 'aegis-edr-console', type: 'basic', secret: 'admin@aegis.local:edr-admin' }),
})
let credBody = await cred.json()
if (cred.status !== 201) {
  const list = await (await fetch(SOAR + '/credentials', { headers: H })).json()
  const existing = (list.items || []).find((c) => c.name === 'aegis-edr-console')
  credBody = { id: existing?.id, masked: existing?.masked }
}
ok('vault credential available', !!credBody.id, credBody.masked || '')
await fetch(SOAR + '/integrations/aegis-edr', {
  method: 'PATCH', headers: H, body: JSON.stringify({ credentialId: credBody.id }),
})
const ints3 = await (await fetch(SOAR + '/integrations', { headers: H })).json()
ok('credential linked', (ints3.items || []).find((i) => i.key === 'aegis-edr')?.hasCredential === true)

// 5. new node types published to the builder
const nodeTypes = await (await fetch(SOAR + '/node-types', { headers: H })).json()
const types = (nodeTypes.items || nodeTypes || []).map((n) => n.type)
ok('edr.isolate_host in builder catalog', types.includes('edr.isolate_host'))
ok('edr.lift_isolation in builder catalog', types.includes('edr.lift_isolation'))

// 6. seeded bridge playbook exists
const pbs = await (await fetch(SOAR + '/playbooks', { headers: H })).json()
const pb = (pbs.items || []).find((p) => p.name === 'EDR Containment - Aegis Bridge')
ok('bridge playbook seeded', !!pb)

// 7. full fixture-mode run against a real ingested EDR alert
const alerts = await (await fetch(SOAR + '/alerts?limit=10', { headers: H })).json()
const target = (alerts.items || []).find((a) => a.source === 'edr' && a.severity === 'critical')
ok('critical EDR alert available to trigger on', !!target, target ? target.sourceRef : '')
if (pb && target) {
  const run = await fetch(`${SOAR}/playbooks/${pb.id}/run`, {
    method: 'POST', headers: H, body: JSON.stringify({ alertId: target.id }),
  })
  const runBody = await run.json()
  ok('playbook run started', [200, 201, 202].includes(run.status), JSON.stringify(runBody).slice(0, 120))
  const execId = runBody.executionId || runBody.id || runBody.execId
  let exec = null
  for (let i = 0; i < 20; i++) {
    await new Promise((r) => setTimeout(r, 500))
    exec = await (await fetch(`${SOAR}/executions/${execId}`, { headers: H })).json()
    if (['completed', 'failed', 'cancelled'].includes(exec.status)) break
  }
  ok('execution completed', exec?.status === 'completed', `status=${exec?.status}`)
  const steps = exec?.nodeRuns || []
  const edrStep = steps.find((s) => s.nodeType === 'edr.isolate_host' || (s.output && s.output.edr))
  const out = edrStep?.output?.edr || edrStep?.output
  ok('EDR containment proposed (fixture)', !!out && (out.status === 'pending_approval' || !!out.responseId), JSON.stringify(out || {}).slice(0, 140))
  ok('notification step ran', steps.some((s) => s.nodeKey === 'notify' && s.status === 'succeeded'))
}

const failed = results.filter((r) => !r.pass)
console.log('---- ' + (results.length - failed.length) + '/' + results.length + ' passed ----')
process.exit(failed.length ? 1 : 0)
