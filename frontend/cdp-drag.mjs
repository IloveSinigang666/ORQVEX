// Verifies the dragDropEnabled fix: HTML5 drag from the palette onto the
// React Flow canvas inside the REAL desktop webview.
import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];
const errors = [];
page.on('pageerror', (e) => { errors.push(String(e)); console.log('PAGEERROR', String(e).slice(0, 220)); });
page.on('console', (m) => { if (m.type() === 'error') { errors.push(m.text()); console.log('CONSOLE-ERR', m.text().slice(0, 220)); } });

await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);

// SPA-navigate to the builder.
await page.evaluate(() => { window.history.pushState({}, '', '/builder'); window.dispatchEvent(new PopStateEvent('popstate')); });
await page.waitForTimeout(2500);

const before = (await page.evaluate(() => window.__soarDebug?.()))?.nodeIds?.length ?? 0;
console.log('nodes before drag:', before);

// Drag the "Manual run" palette item onto the canvas pane.
const src = page.getByText('Manual run', { exact: true }).first();
const dst = page.locator('.react-flow__pane').first();
await src.dragTo(dst, { targetPosition: { x: 300, y: 200 } });
await page.waitForTimeout(1200);

const after = (await page.evaluate(() => window.__soarDebug?.()))?.nodeIds?.length ?? 0;
console.log('nodes after drag:', after);

// A second drag for good measure: "Log entry".
const src2 = page.getByText('Log entry', { exact: true }).first();
await src2.dragTo(dst, { targetPosition: { x: 550, y: 260 } });
await page.waitForTimeout(1200);
const after2 = (await page.evaluate(() => window.__soarDebug?.()))?.nodeIds?.length ?? 0;
console.log('nodes after second drag:', after2);

// Connect + save to prove the whole flow still works.
const dbg = await page.evaluate(() => window.__soarDebug?.());
if (dbg?.nodeIds?.length === 2) {
  await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
  await page.waitForTimeout(300);
}
await page.locator('.react-flow__node').filter({ hasText: 'Write to the execution log' }).first().click();
await page.waitForTimeout(600);
await page.evaluate(() => {
  const inputs = [...document.querySelectorAll('input, textarea')];
  for (const e of inputs) {
    const wrap = e.closest('label') ?? e.parentElement;
    if (wrap && /message/i.test(wrap.innerText) && e.offsetParent) {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set
        ?? Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, 'value')?.set;
      setter.call(e, 'drag verification log');
      e.dispatchEvent(new Event('input', { bubbles: true }));
      return true;
    }
  }
  return false;
});
await page.locator('[data-testid="builder-name"]').fill('Drag Verification');
await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3000);
const chip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', chip);
console.log('ERRORS TOTAL:', errors.length);
process.exit(0);
