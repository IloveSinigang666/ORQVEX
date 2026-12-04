// Typed API wrapper. On web this speaks fetch to the Go API with a Bearer
// token from localStorage; on desktop the same calls ride the control pipe
// via the transport abstraction (the service injects the JWT per request —
// the UI holds no token). A 401 anywhere clears the web session so the app
// falls back to the login screen.
import { transport, isDesktop } from './transport'

const BASE: string = (import.meta.env.VITE_API_URL as string | undefined) ?? 'http://localhost:8080'

export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.status = status
  }
}

export function getToken(): string | null {
  try { return localStorage.getItem('soar-token') } catch { return null }
}

export function setTokens(access: string, refresh: string) {
  try {
    localStorage.setItem('soar-token', access)
    localStorage.setItem('soar-refresh', refresh)
  } catch { /* storage unavailable */ }
}

export function clearTokens() {
  try {
    localStorage.removeItem('soar-token')
    localStorage.removeItem('soar-refresh')
  } catch { /* ignore */ }
}

export interface ApiOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'DELETE'
  body?: unknown
  raw?: boolean // return text instead of parsed JSON
}

export async function api<T>(path: string, opts: ApiOptions = {}): Promise<T> {
  const token = getToken()

  // Desktop: the bridge injects Authorization per request; sending the
  // web token would shadow it. Web: attach the stored token.
  const headers: Record<string, string> = {}
  if (!isDesktop() && token) headers.Authorization = `Bearer ${token}`

  const method = opts.method ?? 'GET'
  const body = opts.body !== undefined ? JSON.stringify(opts.body) : undefined

  const res = await transport.call(method, path, body, headers)

  if (res.status === 401 && token) {
    // Session expired or revoked — force re-login on next render (web).
    clearTokens()
  }
  if (res.status === 0) {
    throw new ApiError(res.body || 'transport failure', 0)
  }
  if (res.status >= 400) {
    let msg = `${res.status} request failed`
    try {
      const parsed = JSON.parse(res.body) as { error?: string }
      if (parsed.error) msg = parsed.error
    } catch { /* non-JSON error body */ }
    throw new ApiError(msg, res.status)
  }
  if (opts.raw) return res.body as T
  if (res.status === 204 || res.body === '') return undefined as T
  return JSON.parse(res.body) as T
}

export const API_BASE = BASE
