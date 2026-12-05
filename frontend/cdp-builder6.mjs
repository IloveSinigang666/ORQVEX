import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

// Reload for a clean canvas, then build the same two-node graph.
await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);
await page.locator('[data-testid="builder-name"]').fill('CDP Builder Check');
for (const label of ['Manual', 'Log entry']) {
  const hit = page.locator(`text=${label}`).first();
  if (await hit.count()) { await hit.dblclick(); await page.waitForTimeout(400); }
}
const dbg = await page.evaluate(() => window.__soarDebug?.());
if (dbg?.nodeIds?.length === 2) {
  await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
  await page.waitForTimeout(400);
}

// Capture ALL network responses to /playbooks while saving.
const respLog = [];
page.on('response', (r) => { if (r.url().includes('/playbooks')) respLog.push(`${r.status()} ${r.url().slice(-40)}`); });
page.on('requestfailed', (r) => { if (r.url().includes('/playbooks')) respLog.push(`FAILED ${r.url().slice(-40)} ${r.failure()?.errorText}`); });

await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3500);

console.log('network:', JSON.stringify(respLog));
const versionChip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', versionChip);

// Toasts + issues panel content.
const bodyText = (await page.locator('body').innerText()).slice(0, 1500);
const interesting = bodyText.split('\n').filter((l) =>
  /save|fail|error|issue|invalid|compile|created|toast/i.test(l));
console.log('---RELEVANT LINES---');
console.log(interesting.join('\n').slice(0, 800));
process.exit(0);
