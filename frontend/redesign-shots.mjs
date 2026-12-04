import { chromium } from 'playwright'

// Redesign verification: captures light + dark themes across key pages.
const b = await chromium.launch()
const p = await b.newPage({ viewport: { width: 1600, height: 1000 } })

async function setTheme(theme) {
  await p.evaluate((t) => localStorage.setItem('soar-theme', t), theme)
}

await p.goto('http://localhost:5173', { waitUntil: 'networkidle' })
await setTheme('light')
await p.reload({ waitUntil: 'networkidle' })
await p.waitForTimeout(400)
await p.screenshot({ path: '../docs/screenshots/redesign-login-light.png' })

await p.click('button[type="submit"]')
await p.waitForSelector('aside', { timeout: 15000 })
await p.waitForTimeout(1800)
await p.screenshot({ path: '../docs/screenshots/redesign-overview-light.png' })

await p.goto('http://localhost:5173/alerts', { waitUntil: 'networkidle' })
await p.waitForTimeout(900)
await p.locator('tbody tr').first().click()
await p.waitForTimeout(800)
await p.screenshot({ path: '../docs/screenshots/redesign-alerts-light.png' })

await p.goto('http://localhost:5173/builder', { waitUntil: 'networkidle' })
await p.waitForTimeout(1500)
await p.screenshot({ path: '../docs/screenshots/redesign-builder-light.png' })

// Dark theme pass
await setTheme('dark')
await p.goto('http://localhost:5173/', { waitUntil: 'networkidle' })
await p.waitForTimeout(1600)
await p.screenshot({ path: '../docs/screenshots/redesign-overview-dark.png' })

await p.goto('http://localhost:5173/executions', { waitUntil: 'networkidle' })
await p.waitForTimeout(900)
await p.screenshot({ path: '../docs/screenshots/redesign-executions-dark.png' })

await p.goto('http://localhost:5173/incidents', { waitUntil: 'networkidle' })
await p.waitForTimeout(900)
await p.screenshot({ path: '../docs/screenshots/redesign-incidents-dark.png' })

await p.goto('http://localhost:5173/integrations', { waitUntil: 'networkidle' })
await p.waitForTimeout(900)
await p.screenshot({ path: '../docs/screenshots/redesign-integrations-dark.png' })

await b.close()
console.log('redesign screenshots saved')
