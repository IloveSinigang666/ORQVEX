import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);

await page.locator('[data-testid="builder-name"]').fill('CDP Builder Check');
// Correct palette labels: 'Manual run' (trigger) and 'Log entry' (utility).
for (const label of ['Manual run', 'Log entry']) {
  const hit = page.getByText(label, { exact: true }).first();
  const n = await hit.count();
  console.log(`palette "${label}":`, n);
  if (n) { await hit.dblclick(); await page.waitForTimeout(500); }
}
const dbg = await page.evaluate(() => window.__soarDebug?.());
console.log('nodes:', JSON.stringify(dbg?.nodeIds));
if (dbg?.nodeIds?.length === 2) {
  await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
  await page.waitForTimeout(400);
}

// Validate first, capturing the issues panel verbatim.
await page.locator('button:has-text("Validate")').first().click();
await page.waitForTimeout(1500);
const panelText = await page.evaluate(() => {
  // The issues panel: find the element containing 'issues' or the list near Validate.
  const candidates = [...document.querySelectorAll('div,aside,section')].filter((e) =>
    /issue|warning|error/i.test(e.className));
  return candidates.map((e) => e.innerText.slice(0, 300)).join(' ||| ').slice(0, 1200);
});
console.log('---PANEL---');
console.log(panelText || '(no panel text)');

// Save with network capture.
const respLog = [];
page.on('response', (r) => { if (r.url().includes('/playbooks')) respLog.push(`${r.status()}`); });
page.on('requestfailed', (r) => { if (r.url().includes('/playbooks')) respLog.push(`FAILED ${r.failure()?.errorText}`); });
await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3500);
console.log('save network:', JSON.stringify(respLog));
const chip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', chip);
process.exit(0);
