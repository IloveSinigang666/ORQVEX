// Typed fetch wrapper for the Go API. Tokens live in localStorage; a 401
// anywhere clears the session so the app falls back to the login screen.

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
  const headers: Record<string, string> = {}
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'

  const res = await fetch(BASE + path, {
    method: opts.method ?? 'GET',
    headers,
    body: opts.body !== undefined ? JSON.stringify(opts.body) : undefined,
  })

  if (res.status === 401 && token) {
    // Session expired or revoked — force re-login on next render.
    clearTokens()
  }
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`
    try {
      const body = await res.json() as { error?: string }
      if (body.error) msg = body.error
    } catch { /* non-JSON error */ }
    throw new ApiError(msg, res.status)
  }
  if (opts.raw) return (await res.text()) as T
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export const API_BASE = BASE
