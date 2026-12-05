import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

// Click node n2 (log node) on the canvas to open its config panel.
await page.evaluate(() => window.__soarDebug?.());
const node = page.locator('.react-flow__node').filter({ hasText: 'Write to the execution log' }).first();
if (await node.count()) {
  await node.click();
  console.log('clicked log node');
} else {
  await page.locator('.react-flow__node').nth(1).click();
  console.log('clicked second node');
}
await page.waitForTimeout(900);

// Dump every visible input/textarea with placeholder + value.
const fields = await page.evaluate(() => {
  return [...document.querySelectorAll('input, textarea')]
    .map((e) => ({
      testid: e.dataset?.testid ?? null,
      placeholder: e.placeholder ?? null,
      value: (e.value ?? '').slice(0, 40),
      visible: !!(e.offsetWidth || e.offsetHeight),
      label: e.closest('label')?.innerText?.slice(0, 40) ?? e.parentElement?.innerText?.slice(0, 40) ?? '',
    }));
});
console.log(JSON.stringify(fields, null, 1).slice(0, 1200));
process.exit(0);
