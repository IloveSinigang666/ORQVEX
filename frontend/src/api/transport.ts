// Transport abstraction (locked rule 8): the dashboard talks to the local
// service over the control pipe on desktop (Tauri `pipe_call`), and over
// plain fetch() on the web build. Failed pipe calls are rethrown as real
// Errors with readable messages - never "unknown error".
import { invoke } from '@tauri-apps/api/core'
import { ApiError } from './client'

/** Raw HTTP-shaped result shared by both transports. */
export interface RawResponse {
  status: number
  body: string
}

export interface Transport {
  call(
    method: 'GET' | 'POST' | 'PATCH' | 'DELETE',
    path: string,
    body?: string,
    headers?: Record<string, string>,
  ): Promise<RawResponse>
}

/** True when running inside the Tauri desktop shell. */
export function isDesktop(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window
}

/**
 * Web transport: fetch against the API base URL. Auth header is added by
 * the caller (client.ts) since only web builds hold tokens.
 */
class WebTransport implements Transport {
  async call(
    method: 'GET' | 'POST' | 'PATCH' | 'DELETE',
    path: string,
    body?: string,
    headers: Record<string, string> = {},
  ): Promise<RawResponse> {
    const all = { ...headers }
    if (body !== undefined) all['Content-Type'] = all['Content-Type'] ?? 'application/json'
    let res: Response
    try {
      res = await fetch(BASE + path, { method, body, headers: all })
    } catch (err) {
      // Network failure - surface the real reason (server down, DNS, ...).
      const reason = err instanceof Error ? err.message : String(err)
      throw new ApiError(`cannot reach SOAR API at ${BASE}: ${reason}`, 0)
    }
    return { status: res.status, body: await res.text() }
  }
}

const BASE: string = (import.meta.env.VITE_API_URL as string | undefined) ?? 'http://localhost:8080'

/**
 * Desktop transport: one framed request per named-pipe connection.
 * The service injects the session JWT per request - the UI holds no token.
 */
class PipeTransport implements Transport {
  async call(
    method: 'GET' | 'POST' | 'PATCH' | 'DELETE',
    path: string,
    body?: string,
    _headers?: Record<string, string>, // unused: the service injects auth
  ): Promise<RawResponse> {
    let raw: string
    try {
      raw = await invoke<string>('pipe_call', { method, path, body: body ?? null })
    } catch (err) {
      // Rust command errors arrive as readable strings already; anything
      // else (objects) is stringified deliberately - never "[object Object]".
      const reason = typeof err === 'string' ? err : err instanceof Error ? err.message : JSON.stringify(err)
      throw new ApiError(`SOAR service unreachable: ${reason}`, 0)
    }
    try {
      const frame = JSON.parse(raw) as { status?: number; body?: string; error?: string }
      if (typeof frame.status !== 'number') {
        throw new Error(`malformed response frame: ${raw.slice(0, 200)}`)
      }
      return { status: frame.status, body: frame.body ?? '' }
    } catch (err) {
      const reason = err instanceof Error ? err.message : String(err)
      throw new ApiError(`SOAR service returned an invalid response: ${reason}`, 0)
    }
  }
}

/** The active transport, chosen once at module load. */
export const transport: Transport = isDesktop() ? new PipeTransport() : new WebTransport()

/** Shape of the service_status payload (Rust `service_status` command). */
export interface ServiceStatus {
  running: boolean
  reason?: string
  status?: {
    name?: string
    version?: string
    pid?: number
    ready?: boolean
    startedAt?: string
    dbPath?: string
    dataDir?: string
    pipeName?: string
    ingestAddr?: string
  }
}

/**
 * Probe the background service FRESH on every call - results are never
 * cached (quality rule: failed probes must not be cached so recovery is
 * detected in under a second).
 */
export async function probeService(): Promise<ServiceStatus> {
  if (!isDesktop()) return { running: true } // web build: API is the "service"
  try {
    const raw = await invoke<string>('service_status')
    return JSON.parse(raw) as ServiceStatus
  } catch (err) {
    const reason = typeof err === 'string' ? err : err instanceof Error ? err.message : JSON.stringify(err)
    return { running: false, reason }
  }
}
