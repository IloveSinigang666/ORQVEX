// Headless smoke test: visits every route, logs in, catches console errors.
import { chromium } from 'playwright'

const BASE = process.env.SMOKE_BASE ?? 'http://localhost:5173'
const routes = ['/', '/alerts', '/incidents', '/tasks', '/playbooks', '/builder',
  '/executions', '/integrations', '/vault', '/analytics', '/reports', '/settings']

const browser = await chromium.launch()
const page = await browser.newPage()

const errors = []
page.on('console', (msg) => {
  if (msg.type() === 'error') errors.push(`[console] ${msg.text().slice(0, 300)}`)
})
page.on('pageerror', (err) => errors.push(`[pageerror] ${String(err).slice(0, 300)}`))

// Login
await page.goto(BASE, { waitUntil: 'networkidle' })
await page.waitForSelector('button[type="submit"]', { timeout: 8000 })
await page.click('button[type="submit"]')
await page.waitForSelector('aside', { timeout: 8000 })
console.log('LOGIN OK')

for (const route of routes) {
  const before = errors.length
  await page.goto(`${BASE}${route}`, { waitUntil: 'networkidle' })
  await page.waitForTimeout(700)
  const body = await page.textContent('body')
  const rendered = body && body.length > 200
  console.log(`${errors.length > before ? 'ERRORS' : 'OK    '} ${route} (rendered=${rendered})`)
}

// Interaction probes
await page.goto(`${BASE}/alerts`, { waitUntil: 'networkidle' })
await page.waitForTimeout(400)
const firstRow = page.locator('tbody tr').first()
if (await firstRow.count()) {
  await firstRow.click()
  await page.waitForTimeout(500)
  const drawerText = await page.textContent('body')
  console.log(`DRAWER ${drawerText.includes('Dedup key') || drawerText.includes('Indicators') ? 'OK' : 'MISSING'}`)
}

await page.goto(`${BASE}/builder`, { waitUntil: 'networkidle' })
await page.waitForTimeout(1200)
const nodes = await page.locator('.react-flow__node').count()
console.log(`BUILDER nodes=${nodes}`)
const simBtn = page.getByRole('button', { name: 'Simulate' })
if (await simBtn.count()) {
  await simBtn.click()
  await page.waitForTimeout(6000)
  const consoleText = await page.textContent('body')
  console.log(`SIMULATION ${consoleText.includes('simulation') || consoleText.includes('Simulation') ? 'OK' : 'MISSING'}`)
}

// Theme toggle
await page.goto(`${BASE}/`, { waitUntil: 'networkidle' })
const isDark = await page.evaluate(() => document.documentElement.classList.contains('dark'))
console.log(`THEME dark=${isDark}`)

console.log('---- SUMMARY ----')
if (errors.length === 0) console.log('ZERO console/page errors across all routes')
else { console.log(`${errors.length} errors:`); for (const e of errors.slice(0, 25)) console.log('  ' + e) }

await browser.close()
process.exit(errors.length ? 1 : 0)
