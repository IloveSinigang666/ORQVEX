// Shared loader for local dev credentials used by the gate / verification
// scripts. backend/.env is git-ignored, so no secrets live in tracked source.
// process.env wins over the file so other environments can override.
import { readFileSync } from 'node:fs'

export function loadGateEnv() {
  const file = {}
  try {
    const text = readFileSync(new URL('../backend/.env', import.meta.url), 'utf8')
    for (const line of text.split(/\r?\n/)) {
      const m = line.match(/^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*?)\s*$/)
      if (m && m[2]) file[m[1]] = m[2]
    }
  } catch {
    // no backend/.env — rely on process.env alone
  }
  const get = (key) => process.env[key] || file[key]
  return {
    adminEmail: 'admin@company.com',
    adminPassword: get('SOAR_ADMIN_PASSWORD'),
    ingestHmacSecret: get('SOAR_INGEST_HMAC_SECRET'),
  }
}
