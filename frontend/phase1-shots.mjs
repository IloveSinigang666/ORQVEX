import { chromium } from 'playwright'

const b = await chromium.launch()
const p = await b.newPage({ viewport: { width: 1520, height: 900 } })
await p.goto('http://localhost:5173', { waitUntil: 'networkidle' })
await p.click('button[type="submit"]')
await p.waitForSelector('aside')
await p.waitForTimeout(1000)

// Live alert inbox + drawer
await p.goto('http://localhost:5173/alerts', { waitUntil: 'networkidle' })
await p.waitForTimeout(800)
await p.locator('tbody tr').first().click()
await p.waitForTimeout(900)
await p.screenshot({ path: '../docs/screenshots/phase1-alerts-live.png' })

// Live incident workspace
await p.goto('http://localhost:5173/incidents', { waitUntil: 'networkidle' })
await p.waitForTimeout(1000)
await p.screenshot({ path: '../docs/screenshots/phase1-incident-live.png' })

// Audit section in settings (live chain verification)
await p.goto('http://localhost:5173/settings', { waitUntil: 'networkidle' })
await p.waitForTimeout(400)
const auditBtn = p.locator('button', { hasText: 'Audit log' }).first()
if (await auditBtn.count()) await auditBtn.click()
await p.waitForTimeout(900)
await p.screenshot({ path: '../docs/screenshots/phase1-audit-live.png' })

await b.close()
console.log('phase1 screenshots saved')
