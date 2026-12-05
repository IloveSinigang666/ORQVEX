import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

// Click node n2 to open its config panel.
await page.locator('.react-flow__node').filter({ hasText: 'Log' }).first().click();
await page.waitForTimeout(800);

// Fill the required "message" field in the schema-driven config panel.
const msgInput = page.locator('textarea, input').filter({ hasNot: page.locator('[data-testid="builder-name"]') }).nth(1);
const inputs = await page.locator('.react-flow__node ~ * input, [class*="config"] input, [class*="config"] textarea').all();
console.log('config panel inputs found:', inputs.length);
// Generic: any visible input/textarea inside the right-side config area.
let filled = false;
for (let i = 0; i < inputs.length; i++) {
  const vis = await inputs[i].isVisible().catch(() => false);
  if (vis) {
    await inputs[i].fill('builder check log line').catch(() => {});
    filled = true;
    break;
  }
}
console.log('filled a config field:', filled);

// Fill the name (fresh state after nothing) and save.
await page.locator('[data-testid="builder-name"]').fill('CDP Builder Check').catch(() => {});
await page.locator('[data-testid="builder-save"]').click();
await page.waitForTimeout(3000);
const chip = await page.locator('[data-testid="builder-version"]').innerText().catch(() => '?');
console.log('version chip:', chip);
process.exit(0);
