// Attaches to the desktop webview and probes the Tauri IPC directly:
// which commands are denied, and with what exact error.
import { chromium } from 'playwright';

const cdp = await chromium.connectOverCDP('http://localhost:9222');
const ctx = cdp.contexts()[0];
const page = ctx.pages()[0];
console.log('PAGE:', page.url().slice(0, 60));

const probe = await page.evaluate(async () => {
  const out = {};
  const inv = window.__TAURI_INTERNALS__.invoke;
  for (const cmd of ['service_status', 'pipe_call', 'start_service', 'save_text_file']) {
    try {
      const r = await inv(cmd, cmd === 'pipe_call' ? { method: 'GET', path: '/api/v1/health' } : {});
      out[cmd] = 'OK: ' + String(r).slice(0, 80);
    } catch (e) {
      out[cmd] = 'DENIED/ERR: ' + String(e).slice(0, 160);
    }
  }
  out.plugins = Object.keys(window.__TAURI_INTERNALS__.plugins ?? {});
  out.metadata = JSON.stringify(window.__TAURI_INTERNALS__.metadata ?? {}).slice(0, 200);
  return out;
});
console.log(JSON.stringify(probe, null, 2));
process.exit(0);
