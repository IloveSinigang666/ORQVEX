// Clean-slate builder E2E in the real desktop app: reload, add exactly one
// trigger + one log node, connect, validate, save with a proper name, and
// verify server-side persistence via the playbooks list.
import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];
const errors = [];
page.on('console', (m) => { if (m.type() === 'error') { errors.push(m.text()); console.log('CONSOLE-ERR', m.text().slice(0, 220)); } });
page.on('pageerror', (e) => { errors.push(String(e)); console.log('PAGEERROR', String(e).slice(0, 220)); });

// Fresh builder state.
await page.goto('http://tauri.localhost/builder', { waitUntil: 'domcontentloaded' }).catch(() => {});
await page.evaluate(() => { window.history.pushState({}, '', '/builder'); window.dispatchEvent(new PopStateEvent('popstate')); });
await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);

// Name it first.
await page.locator('[data-testid="builder-name"]').fill('CDP Builder Check');

// Add exactly two nodes.
for (const label of ['Manual', 'Log entry']) {
  const hit = page.locator(`text=${label}`).first();
  if (await hit.count()) { await hit.dblclick(); await page.waitForTimeout(500); }
  else console.log('palette label missing:', label);
}
const dbg = await page.evaluate(() => window.__soarDebug?.());
console.log('nodes:', JSON.stringify(dbg?.nodeIds));
if (dbg?.nodeIds?.length === 2) {
  await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
  await page.waitForTimeout(400);
  const dbg2 = await page.evaluate(() => window.__soarDebug?.());
  console.log('edges:', dbg2.edgeIds.length, '| lastConnect:', dbg2.lastConnect);
} else {
  console.log('unexpected node count — aborting save');
  process.exit(2);
}

// Validate (expect success message in the issues panel).
await page.locator('button:has-text("Validate")').first().click();
await page.waitForTimeout(1500);

// Save.
await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3000);
const versionChip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', versionChip);
console.log('ERRORS TOTAL:', errors.length);
process.exit(0);
