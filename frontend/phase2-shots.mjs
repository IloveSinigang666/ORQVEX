import { chromium } from 'playwright'

const b = await chromium.launch()
const p = await b.newPage({ viewport: { width: 1520, height: 900 } })
await p.goto('http://localhost:5173', { waitUntil: 'networkidle' })
await p.click('button[type="submit"]')
await p.waitForSelector('aside')
await p.waitForTimeout(800)

await p.goto('http://localhost:5173/executions', { waitUntil: 'networkidle' })
await p.waitForTimeout(1500)
await p.screenshot({ path: '../docs/screenshots/phase2-executions-live.png' })

await p.goto('http://localhost:5173/playbooks', { waitUntil: 'networkidle' })
await p.waitForTimeout(1000)
await p.screenshot({ path: '../docs/screenshots/phase2-playbooks-live.png' })

// open the first execution detail drawer
await p.goto('http://localhost:5173/executions', { waitUntil: 'networkidle' })
await p.waitForTimeout(1200)
const row = p.locator('tbody tr').first()
if (await row.count()) {
  await row.click()
  await p.waitForTimeout(1200)
  await p.screenshot({ path: '../docs/screenshots/phase2-execution-detail.png' })
}
await b.close()
console.log('phase2 screenshots saved')
