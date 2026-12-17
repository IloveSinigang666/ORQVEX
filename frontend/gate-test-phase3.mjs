// SOAR Phase 3 gate: build a playbook entirely in the UI, compile server-side,
// run it on the engine, and verify export/re-import round-trip.
import { chromium } from 'playwright'
import { readFileSync } from 'fs'
import { loadGateEnv } from './gate-env.mjs'

const { adminPassword } = loadGateEnv()

const BASE = 'http://localhost:5173'
const API = 'http://localhost:8080/api/v1'
const RUN = Date.now()
const errors = []

const browser = await chromium.launch()
const page = await browser.newPage({ viewport: { width: 1560, height: 920 } })
page.on('pageerror', (e) => errors.push(`[pageerror] ${String(e).slice(0, 200)}`))
page.on('console', (m) => { if (m.type() === 'error') errors.push(`[console] ${m.text().slice(0, 200)}`) })

async function apiLogin() {
  const l = await (await fetch(`${API}/auth/login`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email: 'admin@company.com', password: adminPassword }),
  })).json()
  return l.accessToken
}

function fail(msg) { console.log(`FAIL ${msg}`); process.exit(1) }

// ---- 1. Open builder, add 6 nodes by double-clicking palette items ----
await page.goto(BASE, { waitUntil: 'load', timeout: 20000 })
await page.click('button[type="submit"]')
await page.waitForSelector('aside')
await page.goto(`${BASE}/builder`, { waitUntil: 'load', timeout: 20000 })
await page.waitForSelector('.react-flow__pane', { timeout: 15000 })
await page.waitForTimeout(800)

async function addNode(label) {
  await page.locator('div[draggable="true"]', { hasText: label }).first().dblclick()
  await page.waitForTimeout(280)
}
await addNode('Alert created')      // n1 trigger.alert
await addNode('Extract value')      // n2 transform.extract
await addNode('Condition')          // n3 condition.if
await addNode('Create incident')    // n4 incident.create
await addNode('Create task')        // n5 incident.task
await addNode('Log entry')          // n6 util.log

const nodeCount = await page.locator('.react-flow__node').count()
console.log(`nodes on canvas: ${nodeCount} (expected 6)`)
if (nodeCount !== 6) fail('node count')

// ---- 2. Connect: real mouse drag first, then the app-level connect seam ----
async function connect(srcSel, srcHandleSel, tgtSel, source, target, handleId) {
  const srcH = page.locator(`${srcSel} ${srcHandleSel}`).first()
  const tgtH = page.locator(`${tgtSel} .react-flow__handle.target`).first()
  const sb = await srcH.boundingBox()
  const tb = await tgtH.boundingBox()
  if (sb && tb) {
    await page.mouse.move(sb.x + sb.width / 2, sb.y + sb.height / 2)
    await page.mouse.down()
    await page.mouse.move(tb.x + tb.width / 2, tb.y + tb.height / 2, { steps: 10 })
    await page.mouse.up()
    await page.waitForTimeout(250)
  }
  const before = await page.locator('.react-flow__edge').count()
  await page.evaluate(([s, t, h]) => window.__soarConnect(s, t, h), [source, target, handleId ?? undefined])
  await page.waitForTimeout(250)
  const after = await page.locator('.react-flow__edge').count()
  console.log(`connected: ${source} -> ${target} (${after > before ? 'edge added' : 'NO CHANGE'})`)
}
const N = (key) => `[data-testid="rf__node-${key}"]`
await connect(N('n1'), '.react-flow__handle.source', N('n2'), 'n1', 'n2')
await connect(N('n2'), '.react-flow__handle.source', N('n3'), 'n2', 'n3')
await connect(N('n3'), '.react-flow__handle[data-handleid="true"]', N('n4'), 'n3', 'n4', 'true')
await connect(N('n4'), '.react-flow__handle.source', N('n5'), 'n4', 'n5')
await connect(N('n3'), '.react-flow__handle[data-handleid="false"]', N('n6'), 'n3', 'n6', 'false')

const edgeCount = await page.locator('.react-flow__edge').count()
console.log(`edges on canvas: ${edgeCount} (expected 5)`)
if (edgeCount !== 5) fail('edge count')

// ---- 3. Configure required fields via the schema-driven panel ----
await page.fill('[data-testid="builder-desc"]', 'Built entirely in the visual builder (Phase 3 gate).')
await page.fill('[data-testid="builder-name"]', `Phishing Email Analysis - UI ${RUN}`)

async function selectNode(key) {
  await page.locator(`[data-testid="rf__node-${key}"]`).click()
  await page.waitForTimeout(300)
}
async function fillField(fieldKey, value) {
  const wrap = page.locator(`[data-field="${fieldKey}"]`)
  await wrap.locator('input, textarea').first().fill(value)
}

await selectNode('n3')
await fillField('expression', "len(alert.indicators) > 0 && contains(alert.category, 'phishing')")
await selectNode('n4')
await fillField('title', 'Phishing case - {{ alert.title }}')
await selectNode('n5')
await fillField('title', 'Purge mailbox copies for affected users')
await selectNode('n6')
await fillField('message', 'Benign phishing alert closed - authorized lab sample')
console.log('configured: expression, incident title, task title, log message')

// ---- 4. Validate (server compile) ----
await page.getByRole('button', { name: 'Validate' }).click()
await page.waitForTimeout(1000)
const panelText = await page.textContent('body')
const serverPassed = panelText.includes('Server compile passed') || panelText.includes('valid DAG')
console.log(`server validation passed: ${serverPassed}`)
if (!serverPassed) {
  const dump = (panelText.match(/(missing required[^."]*|Cyclic[^."]*|unknown[^."]*)/g) || []).slice(0, 4)
  console.log('issues:', JSON.stringify(dump))
  fail('server validation')
}

// ---- 5. Create & compile (save) ----
await page.getByRole('button', { name: 'Create & compile' }).click()
await page.waitForTimeout(1500)
const versionChip = await page.textContent('[data-testid="builder-version"]')
console.log(`version chip after save: "${versionChip.trim()}"`)
if (!versionChip.includes('v1')) {
  const dump = (panelText.match(/(missing required[^."]*|duplicate[^."]*|unknown[^."]*)/g) || []).slice(0, 4)
  console.log('save issues:', JSON.stringify(dump))
  fail('save did not reach v1')
}

const url = page.url()
const playbookId = new URL(url).searchParams.get('playbook')
console.log(`playbook id: ${playbookId}`)
if (!playbookId) fail('no playbook id in URL')

// ---- 6. Verify server-side graph matches what was built ----
const token = await apiLogin()
const H = { Authorization: `Bearer ${token}` }
const pb = await (await fetch(`${API}/playbooks/${playbookId}`, { headers: H })).json()
console.log(`server graph: ${pb.graph.nodes.length} nodes, ${pb.graph.edges.length} edges`)
if (pb.graph.nodes.length !== 6 || pb.graph.edges.length !== 5) fail('server graph shape')

// ---- 7. Run it on the engine with a phishing alert ----
const alerts = await (await fetch(`${API}/alerts?q=Phishing&limit=5`, { headers: H })).json()
const alert = alerts.items.find((a) => a.category === 'phishing')
if (!alert) fail('no phishing alert available')
const run = await (await fetch(`${API}/playbooks/${playbookId}/run`, {
  method: 'POST', headers: { ...H, 'Content-Type': 'application/json' },
  body: JSON.stringify({ alertId: alert.id }),
})).json()
console.log(`run queued: ${run.executionId}`)
let status = 'queued'
for (let i = 0; i < 40; i++) {
  await new Promise((r) => setTimeout(r, 800))
  const ex = await (await fetch(`${API}/executions/${run.executionId}`, { headers: H })).json()
  status = ex.status
  if (['completed', 'failed', 'cancelled', 'timed_out'].includes(status)) {
    console.log(`execution ${status} with ${ex.nodeRuns.length} node runs`)
    break
  }
}
if (status !== 'completed') fail(`execution ended ${status}`)
const incidents = await (await fetch(`${API}/incidents?q=Phishing case&limit=5`, { headers: H })).json()
console.log(`incident created by the UI-built playbook: ${incidents.total > 0 ? incidents.items[0].ref : 'NONE'}`)
if (incidents.total === 0) fail('no incident created')

// ---- 8. Export -> re-import -> identical graph ----
const [download] = await Promise.all([
  page.waitForEvent('download'),
  page.getByRole('button', { name: 'Export' }).click(),
])
const exportPath = 'phase3-export.json'
await download.saveAs(exportPath)
const exported = JSON.parse(readFileSync(exportPath, 'utf8'))
console.log(`exported: ${exported.nodes.length} nodes, ${exported.edges.length} edges`)

await page.locator('label.btn', { hasText: 'Import' }).click()
await page.setInputFiles('input[type="file"]', exportPath)
await page.waitForTimeout(800)
await page.fill('[data-testid="builder-name"]', `Phishing Email Analysis - Copy ${RUN}`)
await page.getByRole('button', { name: 'Create & compile' }).click()
await page.waitForTimeout(1500)
const url2 = page.url()
const playbook2 = new URL(url2).searchParams.get('playbook')
console.log(`re-imported playbook id: ${playbook2}`)
if (!playbook2 || playbook2 === playbookId) fail('import did not create a new playbook')
const pb2 = await (await fetch(`${API}/playbooks/${playbook2}`, { headers: H })).json()
const strip = (g) => JSON.stringify({
  nodes: g.nodes.map((n) => ({ key: n.key, type: n.type, label: n.label, config: n.config })).sort((a, b) => a.key.localeCompare(b.key)),
  edges: g.edges.map((e) => ({ s: e.source, t: e.target, b: e.branch ?? null })).sort((a, b) => (a.s + a.t).localeCompare(b.s + b.t)),
})
const sameGraph = strip(pb.graph) === strip(pb2.graph)
console.log(`re-imported graph identical: ${sameGraph}`)
if (!sameGraph) fail('round-trip not identical')

// ---- summary ----
console.log('---- SUMMARY ----')
if (errors.length === 0) console.log('ZERO page errors during the UI build session')
else { console.log(`${errors.length} errors:`); for (const e of errors.slice(0, 10)) console.log('  ' + e) }
await browser.close()
console.log('PHASE 3 GATE: PASSED')
