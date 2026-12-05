import { chromium } from 'playwright';

const browser = await chromium.launch();
const page = await browser.newPage();
page.on('console', (m) => { if (m.type() === 'error') console.log('CONSOLE-ERR', m.text().slice(0, 300)); });
page.on('pageerror', (e) => console.log('PAGEERROR', String(e).slice(0, 300)));
page.on('requestfailed', (r) => console.log('REQFAIL', r.method(), r.url().slice(0, 120), r.failure()?.errorText));

await page.goto('http://localhost:5173/', { waitUntil: 'domcontentloaded' });
await page.waitForTimeout(4000);
const text = (await page.locator('body').innerText().catch(() => '(inner text failed)')).slice(0, 500);
console.log('---BODY AT BOOT---');
console.log(text);
const email = await page.locator('input[type="email"]').count();
console.log('email inputs:', email);
await browser.close();
