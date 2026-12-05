import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

// Fill the required Message* field (identified by its label).
const filled = await page.evaluate(() => {
  const inputs = [...document.querySelectorAll('input, textarea')];
  for (const e of inputs) {
    const wrap = e.closest('label') ?? e.parentElement;
    if (wrap && /message/i.test(wrap.innerText) && e.offsetParent) {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set
        ?? Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, 'value')?.set;
      setter.call(e, 'builder check log line');
      e.dispatchEvent(new Event('input', { bubbles: true }));
      return true;
    }
  }
  return false;
});
console.log('message filled:', filled);

await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3500);
const chip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', chip);
process.exit(0);
