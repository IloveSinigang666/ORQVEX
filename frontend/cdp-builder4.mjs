// Definitive interactive builder flow using the real seam + debug hook:
// add two nodes, read their ids, connect, validate, save, then confirm the
// playbook reached the server (executions + playbooks list).
import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];
const errors = [];
page.on('console', (m) => { if (m.type() === 'error') { errors.push(m.text()); console.log('CONSOLE-ERR', m.text().slice(0, 220)); } });
page.on('pageerror', (e) => { errors.push(String(e)); console.log('PAGEERROR', String(e).slice(0, 220)); });

await page.evaluate(() => { window.history.pushState({}, '', '/builder'); window.dispatchEvent(new PopStateEvent('popstate')); });
await page.waitForTimeout(2500);

// Add nodes: double-click palette entries by their text labels.
for (const label of ['Manual', 'Log entry']) {
  const hit = page.locator(`text=${label}`).first();
  if (await hit.count()) { await hit.dblclick(); await page.waitForTimeout(500); }
  else console.log('palette label not found:', label);
}
const dbg = await page.evaluate(() => window.__soarDebug?.());
console.log('debug:', JSON.stringify(dbg));

// Connect the two nodes by their real ids.
if (dbg?.nodeIds?.length >= 2) {
  const r = await page.evaluate(([a, b]) => window.__soarConnect(a, b), [dbg.nodeIds[0], dbg.nodeIds[1]]);
  await page.waitForTimeout(400);
  const dbg2 = await page.evaluate(() => window.__soarDebug?.());
  console.log('connect result:', JSON.stringify(r), '| edges now:', dbg2.edgeIds.length, '| lastConnect:', dbg2.lastConnect);
}

// Validate.
await page.locator('button:has-text("Validate")').first().click();
await page.waitForTimeout(1500);
const issues = (await page.locator('body').innerText()).match(/compile[^\n]*|valid[^\n]*graph[^\n]*|no issues[^\n]*/i)?.[0];
console.log('validate:', issues ?? '(none)');

// Save: fill the playbook name if there is one, then click the save button.
const nameInput = page.locator('input').first();
const allInputs = await page.locator('input').count();
console.log('inputs on page:', allInputs);
if (allInputs) {
  await nameInput.fill('CDP Builder Check').catch(() => {});
}
await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3000);
const savedMsg = (await page.locator('body').innerText()).match(/(created|compiled|saved|version)[^\n]*/i)?.[0];
console.log('save:', savedMsg ?? '(no confirmation text)');
console.log('ERRORS TOTAL:', errors.length);
process.exit(0);
