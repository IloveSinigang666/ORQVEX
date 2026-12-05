import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);
await page.locator('[data-testid="builder-name"]').fill('CDP Builder Check');
for (const label of ['Manual run', 'Log entry']) {
  await page.getByText(label, { exact: true }).first().dblclick();
  await page.waitForTimeout(450);
}
const dbg = await page.evaluate(() => window.__soarDebug?.());
console.log('nodes:', JSON.stringify(dbg?.nodeIds));
await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
await page.waitForTimeout(400);

const respLog = [];
page.on('response', (r) => { if (r.url().includes('/playbooks')) respLog.push(`${r.status()}`); });
page.on('requestfailed', (r) => { if (r.url().includes('/playbooks')) respLog.push(`FAILED ${r.failure()?.errorText}`); });

// NO Validate click — straight to Save (no drawer overlay).
await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3500);
console.log('save network:', JSON.stringify(respLog));
const chip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', chip);
const toasts = (await page.locator('body').innerText()).match(/[^\n]*created[^\n]*|[^\n]*failed[^\n]*/i)?.[0];
console.log('toast:', toasts ?? '(none)');
process.exit(0);
