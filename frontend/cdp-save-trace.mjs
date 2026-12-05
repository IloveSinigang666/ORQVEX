import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];
const errors = [];
page.on('pageerror', (e) => { errors.push(String(e)); console.log('PAGEERROR', String(e).slice(0, 200)); });

await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);

// Install the invoke recorder AFTER reload (it survives SPA navigation).
await page.evaluate(() => {
  window.__calls = [];
  const orig = window.__TAURI_INTERNALS__.invoke;
  window.__TAURI_INTERNALS__.invoke = async (cmd, args, ...rest) => {
    try {
      const r = await orig(cmd, args, ...rest);
      window.__calls.push({ cmd, ok: true, r: String(r).slice(0, 260) });
      return r;
    } catch (e) {
      window.__calls.push({ cmd, ok: false, err: String(e).slice(0, 260) });
      throw e;
    }
  };
});

await page.locator('[data-testid="builder-name"]').fill('CDP Builder Check');
for (const label of ['Manual run', 'Log entry']) {
  await page.getByText(label, { exact: true }).first().dblclick();
  await page.waitForTimeout(400);
}
const dbg = await page.evaluate(() => window.__soarDebug?.());
if (dbg?.nodeIds?.length === 2) {
  await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
  await page.waitForTimeout(300);
}

await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3500);

const calls = await page.evaluate(() => window.__calls);
console.log('--- IPC CALLS ---');
for (const c of calls) console.log(c.ok ? 'OK  ' : 'FAIL', c.cmd, (c.r ?? c.err ?? '').slice(0, 220));
const chip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', chip);
process.exit(0);
