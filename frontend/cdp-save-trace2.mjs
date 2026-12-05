import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];
const errors = [];
page.on('pageerror', (e) => { errors.push(String(e)); console.log('PAGEERROR', String(e).slice(0, 250)); });

await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);

// Native click listener on the save button + toast observer.
await page.evaluate(() => {
  window.__log = [];
  const b = document.querySelector('[data-testid="builder-save"]');
  if (!b) { window.__log.push('button not found at instrument time'); return; }
  b.addEventListener('click', () => window.__log.push('native click fired'), { capture: true });
  document.addEventListener('click', (e) => {
    window.__log.push('doc click on: ' + (e.target.tagName) + '.' + String(e.target.className).slice(0, 40) + ' testid=' + (e.target.dataset?.testid ?? e.target.closest?.('[data-testid]')?.dataset?.testid));
  }, { capture: true, once: false });
});

await page.locator('[data-testid="builder-name"]').fill('CDP Builder Check');
for (const label of ['Manual run', 'Log entry']) {
  await page.getByText(label, { exact: true }).first().dblclick();
  await page.waitForTimeout(400);
}
const dbg = await page.evaluate(() => window.__soarDebug?.());
console.log('nodes:', JSON.stringify(dbg?.nodeIds), 'edges:', JSON.stringify(dbg?.edgeIds));
if (dbg?.nodeIds?.length === 2) {
  await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
  await page.waitForTimeout(300);
}

await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3000);

const log = await page.evaluate(() => window.__log);
console.log('--- CLICK LOG ---');
console.log(JSON.stringify(log, null, 1).slice(0, 600));
const chip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', chip);
const toasts = (await page.locator('body').innerText()).split('\n').filter((l) => /empty|failed|created|saved/i.test(l));
console.log('toast lines:', JSON.stringify(toasts).slice(0, 300));
console.log('PAGEERRORS:', errors.length);
process.exit(0);
