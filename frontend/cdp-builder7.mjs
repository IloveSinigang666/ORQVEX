import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

await page.reload({ waitUntil: 'domcontentloaded' }).catch(() => {});
await page.waitForTimeout(3000);

// What's on the canvas right now (the draft persisted through reload?).
const dbg = await page.evaluate(() => window.__soarDebug?.());
console.log('canvas:', JSON.stringify(dbg));

// Full unfiltered body text — the issues panel verbatim.
const body = (await page.locator('body').innerText()).slice(0, 2500);
console.log('---FULL BODY---');
console.log(body);
process.exit(0);
