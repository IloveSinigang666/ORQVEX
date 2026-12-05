// Full interactive builder flow inside the real desktop webview:
// add nodes from the palette (double-click), connect via the test seam,
// Validate, then Save — reporting every step and any console error.
import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];
const errors = [];
page.on('console', (m) => { if (m.type() === 'error') { errors.push(m.text().slice(0, 200)); console.log('CONSOLE-ERR', m.text().slice(0, 200)); } });
page.on('pageerror', (e) => { errors.push(String(e)); console.log('PAGEERROR', String(e).slice(0, 200)); });

// Navigate to a fresh builder.
await page.evaluate(() => { window.history.pushState({}, '', '/builder'); window.dispatchEvent(new PopStateEvent('popstate')); });
await page.waitForTimeout(2500);

// 1. Palette items (the builder renders the server node registry).
const palette = await page.evaluate(() => {
  const els = [...document.querySelectorAll('[class*="palette"] [class*="item"], [class*="palette"] button, [data-palette] *')];
  return els.slice(0, 12).map((e) => e.textContent.trim()).filter(Boolean);
});
console.log('palette items:', JSON.stringify(palette).slice(0, 300));

// 2. Add two nodes: trigger.manual + util.log — via double-click on their
// palette entries (the UI's add interaction), found by text.
async function addNode(label) {
  const el = page.locator(`text=${label}`).first();
  await el.dblclick();
  await page.waitForTimeout(600);
}
await addNode('Manual');
await addNode('Log');
const after = await page.evaluate(() => document.querySelectorAll('.react-flow__node').length);
console.log('nodes after add:', after);

// 3. Connect via the Playwright seam.
const connected = await page.evaluate(() => {
  if (typeof window.__soarConnect !== 'function') return 'seam missing';
  return window.__soarConnect('t', 'log');
});
console.log('connect:', JSON.stringify(connected));
await page.waitForTimeout(500);
const edges = await page.evaluate(() => document.querySelectorAll('.react-flow__edge').length);
console.log('edges:', edges);

// 4. Validate.
await page.getByRole('button', { name: 'Validate' }).click().catch(async () => {
  // fallback: any button containing Validate
  await page.locator('button:has-text("Validate")').first().click();
});
await page.waitForTimeout(1500);
const validateMsg = (await page.locator('body').innerText()).match(/(compile passed|validation[^\n]*|invalid[^\n]*)/i)?.[0];
console.log('validate result:', validateMsg ?? '(no message found)');

// 5. Save (Create & compile / Save version).
const saveBtn = page.locator('button:has-text("Save")').first();
if (await saveBtn.count()) {
  // The save dialog may need a name — fill it if present.
  const nameInput = page.locator('input[placeholder*="name" i]').first();
  if (await nameInput.count()) await nameInput.fill('CDP Builder Test').catch(() => {});
  await saveBtn.click();
  await page.waitForTimeout(2500);
  const saved = (await page.locator('body').innerText()).match(/(saved|version v?\d+|compiled)[^\n]*/i)?.[0];
  console.log('save result:', saved ?? '(no save confirmation)');
} else {
  console.log('no Save button found');
}
console.log('ERRORS TOTAL:', errors.length);
process.exit(0);
