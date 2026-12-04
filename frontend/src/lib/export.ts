// File exports: on desktop a native save dialog writes the file directly;
// on the web build this falls back to a blob download — identical call site.
import { invoke } from '@tauri-apps/api/core'
import { isDesktop } from '../api/transport'

export async function exportText(defaultName: string, contents: string, mime = 'text/plain'): Promise<string> {
  if (isDesktop()) {
    // Rust errors are readable strings; "save cancelled" is a normal
    // outcome, surfaced as null.
    try {
      return await invoke<string>('save_text_file', { fileName: defaultName, contents })
    } catch (err) {
      const msg = typeof err === 'string' ? err : err instanceof Error ? err.message : String(err)
      if (msg === 'save cancelled') return ''
      throw new Error(msg)
    }
  }
  const blob = new Blob([contents], { type: mime })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = defaultName
  a.click()
  URL.revokeObjectURL(url)
  return defaultName
}

// Minimal RFC-4180 CSV serializer (quotes fields containing separators,
// quotes or newlines).
export function toCsv(rows: Array<Record<string, unknown>>, columns: Array<{ key: string; header: string }>): string {
  const esc = (v: unknown) => {
    const s = v === null || v === undefined ? '' : String(v)
    return /[",\n\r]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s
  }
  const head = columns.map((c) => esc(c.header)).join(',')
  const body = rows.map((r) => columns.map((c) => esc(r[c.key])).join(','))
  return [head, ...body].join('\r\n')
}
