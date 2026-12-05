import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const page = cdp.contexts()[0].pages()[0];

const info = await page.evaluate(() => {
  const b = document.querySelector('[data-testid="builder-save"]');
  if (!b) return { found: false };
  const r = b.getBoundingClientRect();
  const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
  return {
    found: true,
    disabled: b.disabled,
    rect: { x: r.x, y: r.y, w: r.width, h: r.height },
    label: b.textContent.trim(),
    topElement: top ? `${top.tagName}.${top.className}`.slice(0, 120) : 'none',
    covered: top !== b && !b.contains(top),
  };
});
console.log(JSON.stringify(info, null, 2));
process.exit(0);
