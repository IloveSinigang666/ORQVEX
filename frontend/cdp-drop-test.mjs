import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];
const errors = [];
page.on('pageerror', (e) => { errors.push(String(e)); console.log('PAGEERROR', String(e).slice(0, 200)); });

await page.evaluate(() => { window.history.pushState({}, '', '/builder'); window.dispatchEvent(new PopStateEvent('popstate')); });
await page.waitForTimeout(2500);

const before = (await page.evaluate(() => window.__soarDebug?.()))?.nodeIds?.length ?? 0;

// Synthetic HTML5 drop: the exact event the browser delivers when a user
// finishes dragging a palette item (dragDropEnabled:false lets these reach
// the page now).
const dropped = await page.evaluate(() => {
  const pane = document.querySelector('.react-flow__pane');
  if (!pane) return 'pane missing';
  const dt = new DataTransfer();
  dt.setData('application/soar-node', 'trigger.manual');
  const drop = new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: dt });
  pane.dispatchEvent(drop);
  return 'dispatched';
});
console.log('synthetic drop:', dropped);
await page.waitForTimeout(800);

const after = (await page.evaluate(() => window.__soarDebug?.()))?.nodeIds?.length ?? 0;
console.log('nodes before:', before, '| after:', after);
console.log('VERDICT:', after > before ? 'drop handler works - drag fix valid' : 'drop handler did not fire');
console.log('ERRORS TOTAL:', errors.length);
process.exit(0);
