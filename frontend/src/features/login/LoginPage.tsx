import { useState } from 'react'
import { Shield, KeyRound, Info, LoaderCircle } from 'lucide-react'
import { useUi } from '../../stores/ui'
import { login } from '../../api/endpoints'

export function LoginPage() {
  const { setSession, toast } = useUi()
  const [email, setEmail] = useState('admin@company.com')
  const [password, setPassword] = useState('soar-admin-3f6b5e12')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    setError('')
    try {
      const user = await login(email, password)
      setSession(user)
      toast(`Signed in as ${user.name} (${user.role})`)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Login failed')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="min-h-[100dvh] flex items-center justify-center p-4 sm:p-6">
      <div className="w-full max-w-[860px] grid md:grid-cols-2 rounded-2xl overflow-hidden glass-pop" style={{ boxShadow: 'var(--shadow-overlay)' }}>
        {/* Brand panel */}
        <div className="hidden md:flex flex-col justify-between p-8 border-r border-border" style={{ background: 'var(--panel-2)' }}>
          <div>
            <div className="flex items-center gap-2.5 mb-8">
              <span className="flex items-center justify-center w-9 h-9 rounded-lg" style={{ background: 'var(--accent)', color: 'var(--accent-fg)' }}>
                <Shield size={18} />
              </span>
              <div>
                <div className="text-[16px] font-semibold leading-5 tracking-tight">SOAR</div>
                <div className="text-[11px] text-fg-subtle">Security Orchestration, Automation &amp; Response</div>
              </div>
            </div>
            <ul className="space-y-3 text-[13px] text-fg-muted">
              {[
                'Authenticated webhook ingestion with HMAC verification',
                'Playbook automation on a durable execution engine',
                'Incident workspace with audit-backed timelines',
                'Hash-chained, tamper-evident audit log',
                'Role-based access control and approval gates',
              ].map((t) => (
                <li key={t} className="flex gap-2.5">
                  <span className="mt-0.5 shrink-0" style={{ color: 'var(--accent)' }}>▸</span>{t}
                </li>
              ))}
            </ul>
          </div>
          <div className="text-[11px] text-fg-subtle leading-5 border-t border-border pt-4">
            Connected to the live SOAR API - ingested alerts, incidents and the audit chain
            are real database records.
          </div>
        </div>

        {/* Sign-in form */}
        <div className="p-8 flex flex-col justify-center" style={{ background: 'var(--panel)' }}>
          <h1 className="text-[20px] font-semibold tracking-tight mb-1">Sign in</h1>
          <p className="text-[13px] text-fg-subtle mb-6">Use your SOC workspace account.</p>
          <form onSubmit={submit} className="space-y-4">
            <div>
              <label className="label" htmlFor="email">Email</label>
              <input id="email" className="input" value={email} onChange={(e) => { setEmail(e.target.value); setError('') }} autoComplete="username" />
            </div>
            <div>
              <label className="label" htmlFor="password">Password</label>
              <input id="password" type="password" className="input" value={password} onChange={(e) => { setPassword(e.target.value); setError('') }} autoComplete="current-password" />
            </div>
            {error && (
              <p className="text-[12px]" role="alert" style={{ color: 'var(--sev-critical-fg)' }}>{error}</p>
            )}
            <button type="submit" className="btn btn-primary w-full" disabled={busy}>
              {busy ? <LoaderCircle size={14} className="animate-spin" /> : <KeyRound size={14} />}
              {busy ? 'Signing in…' : 'Sign in'}
            </button>
          </form>
          <div className="mt-6 flex gap-2 items-start rounded-md p-3" style={{ background: 'var(--panel-2)', border: '1px solid var(--border)' }}>
            <Info size={14} className="shrink-0 mt-0.5" style={{ color: 'var(--accent)' }} />
            <p className="text-[11.5px] text-fg-muted leading-4">
              Demo accounts: <span className="id-mono">admin@company.com</span> (admin),
              <span className="id-mono"> maya.chen@company.com</span> (analyst - password{' '}
              <span className="id-mono">soar-analyst-demo</span>). Production uses SSO/MFA.
            </p>
          </div>
        </div>
      </div>
    </div>
  )
}
