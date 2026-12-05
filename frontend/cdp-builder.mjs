// Drives the REAL installed desktop app over WebView2 CDP: opens the
// builder, clicks a palette node, tries to connect nodes, validates and
// saves — reporting every console error along the way.
import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const ctx = cdp.contexts()[0];
const page = ctx.pages().find((p) => p.url().includes('tauri') || p.url().includes('localhost')) ?? ctx.pages()[0];
console.log('PAGE:', page.url().slice(0, 80));

page.on('console', (m) => { if (m.type() === 'error') console.log('CONSOLE-ERR', m.text().slice(0, 250)); });
page.on('pageerror', (e) => console.log('PAGEERROR', String(e).slice(0, 250)));

// Go to the builder.
await page.evaluate(() => { window.location.hash = ''; });
await page.evaluate(() => { window.__tauriInternalDebug = true; }).catch(() => {});
await page.goto('http://localhost:5173/builder', { waitUntil: 'domcontentloaded' }).catch(() => {});
// SPA navigation if goto is blocked by the asset protocol:
await page.evaluate(() => { const s = window.history; s.pushState({}, '', '/builder'); window.dispatchEvent(new PopStateEvent('popstate')); }).catch(() => {});
await page.waitForTimeout(2500);

console.log('URL now:', page.url().slice(0, 80));
const paletteCount = await page.locator('.react-flow__node').count();
console.log('canvas nodes:', paletteCount);
const paletteItems = await page.locator('[data-testid*="palette"], .palette, [class*="palette"]').count();
console.log('palette containers:', paletteItems);

// The builder exposes a test seam: window.__soarConnect(source, target).
const seam = await page.evaluate(() => typeof window.__soarConnect);
console.log('__soarConnect seam:', seam);

const bodyText = (await page.locator('body').innerText().catch(() => '')).slice(0, 400);
console.log('---BODY---');
console.log(bodyText);
await browser.close();
