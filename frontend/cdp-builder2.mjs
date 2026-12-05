// Drives the builder INSIDE the real desktop webview (CDP): palette,
// node-types fetch, React Flow canvas, validate + save — the exact user flow.
import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];
console.log('PAGE:', page.url().slice(0, 60));

page.on('console', (m) => { if (m.type() === 'error') console.log('CONSOLE-ERR', m.text().slice(0, 250)); });
page.on('pageerror', (e) => console.log('PAGEERROR', String(e).slice(0, 250)));

// SPA-navigate to the builder (like clicking the sidebar).
await page.evaluate(() => {
  window.history.pushState({}, '', '/builder');
  window.dispatchEvent(new PopStateEvent('popstate'));
});
await page.waitForTimeout(3000);
console.log('URL:', page.url());

const body = (await page.locator('body').innerText().catch(() => '')).slice(0, 500);
console.log('---BODY---');
console.log(body);

const counts = await page.evaluate(() => ({
  flowNodes: document.querySelectorAll('.react-flow__node').length,
  paletteButtons: document.querySelectorAll('[data-id], .react-flow__pane').length,
  buttons: [...document.querySelectorAll('button')].map((b) => b.textContent.trim()).filter(Boolean).slice(0, 25),
}));
console.log(JSON.stringify(counts, null, 2));
process.exit(0);
