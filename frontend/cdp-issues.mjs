import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);
await page.locator('[data-testid="builder-name"]').fill('CDP Builder Check');
for (const label of ['Manual run', 'Log entry']) {
  await page.getByText(label, { exact: true }).first().dblclick();
  await page.waitForTimeout(400);
}
const dbg = await page.evaluate(() => window.__soarDebug?.());
console.log('nodes:', JSON.stringify(dbg?.nodeIds));
await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
await page.waitForTimeout(300);
const dbg2 = await page.evaluate(() => window.__soarDebug?.());
console.log('edges:', JSON.stringify(dbg2?.edgeIds), '| lastConnect:', dbg2?.lastConnect);

await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3000);

// Open the issues drawer if closed, then dump its full text.
const v = page.locator('button:has-text("Validate")').first();
if (await v.count()) { await v.click(); await page.waitForTimeout(1000); }
const drawerText = (await page.locator('body').innerText()).split('\n');
const start = drawerText.findIndex((l) => /validation|issue/i.test(l));
console.log('---AROUND ISSUES---');
console.log(drawerText.slice(Math.max(0, start - 2), start + 12).join('\n'));
process.exit(0);
