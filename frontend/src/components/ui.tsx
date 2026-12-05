import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { X, AlertTriangle } from 'lucide-react'
import { cn, initials } from '../lib/utils'
import type { Severity, ExecStatus, NodeRunStatus, IncidentStatus, AlertStatus, SourceType } from '../mock/types'

// Mount overlays inside the floating shell so dialogs never escape the window.
function ShellPortal({ children }: { children: ReactNode }) {
  const [host, setHost] = useState<HTMLElement | null>(null)
  useEffect(() => {
    setHost(document.getElementById('shell-overlay') ?? document.body)
  }, [])
  return host ? createPortal(children, host) : null
}

// ---- Semantic tone tokens ------------------------------------------------------
// Color never carries meaning alone: every badge also has a text label (§5).

type Tone = 'critical' | 'warning' | 'pending' | 'info' | 'success' | 'neutral' | 'accent'

function toneStyle(tone: Tone): React.CSSProperties {
  switch (tone) {
    case 'critical': return { background: 'var(--sev-critical-bg)', color: 'var(--sev-critical-fg)', border: '1px solid var(--sev-critical-border)' }
    case 'warning': return { background: 'var(--sev-warning-bg)', color: 'var(--sev-warning-fg)', border: '1px solid var(--sev-warning-border)' }
    case 'pending': return { background: 'var(--sev-pending-bg)', color: 'var(--sev-pending-fg)', border: '1px solid var(--sev-pending-border)' }
    case 'info': return { background: 'var(--sev-info-bg)', color: 'var(--sev-info-fg)', border: '1px solid var(--sev-info-border)' }
    case 'success': return { background: 'var(--sev-success-bg)', color: 'var(--sev-success-fg)', border: '1px solid var(--sev-success-border)' }
    case 'neutral': return { background: 'var(--sev-neutral-bg)', color: 'var(--sev-neutral-fg)', border: '1px solid var(--sev-neutral-border)' }
    case 'accent': return { background: 'var(--accent-soft)', color: 'var(--accent)', border: '1px solid color-mix(in srgb, var(--accent) 30%, transparent)' }
  }
}

export function toneFg(tone: Tone): string {
  switch (tone) {
    case 'critical': return 'var(--sev-critical-fg)'
    case 'warning': return 'var(--sev-warning-fg)'
    case 'pending': return 'var(--sev-pending-fg)'
    case 'info': return 'var(--sev-info-fg)'
    case 'success': return 'var(--sev-success-fg)'
    case 'neutral': return 'var(--sev-neutral-fg)'
    case 'accent': return 'var(--accent)'
  }
}

export function toneBg(tone: Tone): string {
  switch (tone) {
    case 'critical': return 'var(--sev-critical)'
    case 'warning': return 'var(--sev-warning)'
    case 'pending': return 'var(--sev-pending)'
    case 'info': return 'var(--sev-info)'
    case 'success': return 'var(--sev-success)'
    case 'neutral': return 'var(--sev-neutral)'
    case 'accent': return 'var(--accent)'
  }
}

// ---- Badges -------------------------------------------------------------------

const SEV_TONES: Record<Severity, Tone> = {
  critical: 'critical', high: 'warning', medium: 'pending', low: 'info', info: 'neutral',
}
const SEV_LABELS: Record<Severity, string> = {
  critical: 'Critical', high: 'High', medium: 'Medium', low: 'Low', info: 'Informational',
}

export function SevBadge({ sev, size }: { sev: Severity; size?: 'sm' }) {
  return (
    <span className={cn('chip', size === 'sm' && 'text-[10px] px-1 py-0')} style={toneStyle(SEV_TONES[sev])}>
      {size === 'sm' ? SEV_LABELS[sev] : SEV_LABELS[sev]}
    </span>
  )
}

export const SEV_BAR_COLORS: Record<Severity, string> = {
  critical: 'var(--sev-critical)', high: 'var(--sev-warning)', medium: 'var(--sev-pending)',
  low: 'var(--sev-info)', info: 'var(--sev-neutral)',
}

const EXEC_TONES: Record<ExecStatus, Tone> = {
  completed: 'success', failed: 'critical', running: 'info', queued: 'neutral',
  cancelled: 'neutral', timed_out: 'pending', waiting_approval: 'warning',
}

export const EXEC_LABELS: Record<ExecStatus, string> = {
  completed: 'completed', failed: 'failed', running: 'running', queued: 'queued',
  cancelled: 'cancelled', timed_out: 'timed out', waiting_approval: 'awaiting approval',
}

export function ExecBadge({ status }: { status: ExecStatus }) {
  return <span className="chip" style={toneStyle(EXEC_TONES[status])}>{EXEC_LABELS[status]}</span>
}

const NODE_RUN_STYLES: Record<NodeRunStatus, string> = {
  succeeded: 'text-[color:var(--sev-success-fg)]', failed: 'text-[color:var(--sev-critical-fg)]',
  running: 'text-[color:var(--sev-info-fg)]', pending: 'text-fg-subtle', skipped: 'text-fg-subtle',
  timed_out: 'text-[color:var(--sev-pending-fg)]', cancelled: 'text-fg-subtle',
  waiting_approval: 'text-[color:var(--sev-warning-fg)]',
}

export const NODE_RUN_COLORS = NODE_RUN_STYLES

const INCIDENT_TONES: Record<IncidentStatus, Tone> = {
  new: 'info', triage: 'pending', investigating: 'warning', contained: 'info',
  eradicated: 'success', recovered: 'success', closed: 'neutral',
}

export function IncidentBadge({ status }: { status: IncidentStatus }) {
  return <span className="chip capitalize" style={toneStyle(INCIDENT_TONES[status])}>{status}</span>
}

const ALERT_STATUS_TONES: Record<AlertStatus, Tone> = {
  new: 'info', assigned: 'pending', escalated: 'critical', closed: 'neutral', duplicate: 'neutral',
}

export function AlertStatusBadge({ status }: { status: AlertStatus }) {
  return <span className="chip capitalize" style={toneStyle(ALERT_STATUS_TONES[status])}>{status}</span>
}

export function SimBadge({ title }: { title?: string }) {
  return (
    <span className="chip" title={title ?? 'Simulated action - no live system contacted'} style={toneStyle('warning')}>
      SIM
    </span>
  )
}

const SOURCE_LABELS: Record<SourceType, string> = {
  siem: 'SIEM', edr: 'EDR', tip: 'TIP', webhook: 'Webhook', manual: 'Manual', import: 'Import',
}

export function SourceChip({ type, name }: { type: SourceType; name?: string }) {
  return (
    <span className="inline-flex items-center gap-1 text-[12px] text-fg-muted min-w-0">
      <span className="rounded px-1 py-px text-[10px] font-semibold uppercase tracking-wide shrink-0"
        style={{ background: 'var(--panel-2)', border: '1px solid var(--border)' }}>{SOURCE_LABELS[type]}</span>
      {name && <span className="truncate max-w-[140px]">{name}</span>}
    </span>
  )
}

// ---- Basic elements -------------------------------------------------------------

export function Avatar({ name, size = 24 }: { name?: string; size?: number }) {
  if (!name || name === 'unassigned') {
    return <span className="inline-flex items-center justify-center rounded-full text-fg-subtle"
      style={{ width: size, height: size, fontSize: 10, border: '1px dashed var(--border-strong)' }}>-</span>
  }
  const palette = ['var(--accent)', 'var(--sev-success)', 'var(--sev-critical)', 'var(--sev-pending)']
  const color = palette[name.length % palette.length]
  return (
    <span title={name} className="inline-flex items-center justify-center rounded-full font-semibold select-none shrink-0"
      style={{ width: size, height: size, fontSize: size * 0.38, background: `color-mix(in srgb, ${color} 16%, transparent)`, color }}>
      {initials(name)}
    </span>
  )
}

export function Toggle({ checked, onChange, disabled }: { checked: boolean; onChange?: (v: boolean) => void; disabled?: boolean }) {
  return (
    <button
      role="switch" aria-checked={checked} disabled={disabled}
      onClick={() => onChange?.(!checked)}
      className={cn('relative rounded-full transition-colors cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed shrink-0')}
      style={{
        height: 18, width: 32,
        background: checked ? 'var(--accent)' : 'var(--hover)',
        border: `1px solid ${checked ? 'var(--accent)' : 'var(--border-strong)'}`,
      }}
    >
      <span className={cn('absolute top-1/2 -translate-y-1/2 rounded-full bg-white transition-all', checked ? 'left-[16px]' : 'left-[2px]')} style={{ width: 12, height: 12 }} />
    </button>
  )
}

export function Tabs({ tabs, active, onChange, className }: { tabs: Array<{ id: string; label: string; count?: number }>; active: string; onChange: (id: string) => void; className?: string }) {
  return (
    <div className={cn('flex items-center gap-1 border-b border-border -mx-1', className)} role="tablist">
      {tabs.map((t) => (
        <button key={t.id} onClick={() => onChange(t.id)} role="tab" aria-selected={active === t.id}
          className={cn('px-3 py-1.5 text-[13px] font-medium border-b-2 -mb-px transition-colors cursor-pointer',
            active === t.id ? 'border-accent text-fg' : 'border-transparent text-fg-muted hover:text-fg')}>
          {t.label}
          {t.count !== undefined && <span className="ml-1.5 text-[11px] text-fg-subtle tabnum">{t.count}</span>}
        </button>
      ))}
    </div>
  )
}

// ---- Overlays -------------------------------------------------------------------

/** Focus the dialog when it opens; restore focus to the trigger on close. */
function useDialogFocus(open: boolean) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const previouslyFocused = document.activeElement as HTMLElement | null
    const raf = requestAnimationFrame(() => ref.current?.focus())
    return () => {
      cancelAnimationFrame(raf)
      previouslyFocused?.focus?.()
    }
  }, [open])
  return ref
}

export function Modal({ open, onClose, title, children, width = 520 }: { open: boolean; onClose: () => void; title: string; children: ReactNode; width?: number }) {
  const ref = useDialogFocus(open)
  useEffect(() => {
    const fn = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    if (open) window.addEventListener('keydown', fn)
    return () => window.removeEventListener('keydown', fn)
  }, [open, onClose])
  if (!open) return null
  return (
    <ShellPortal>
      <div className="pointer-events-auto absolute inset-0 z-50 flex items-start justify-center pt-[10vh]" role="dialog" aria-modal="true" aria-label={title}>
        <div className="absolute inset-0 bg-black/40 backdrop-blur-[2px] fade-in" onClick={onClose} />
        <div ref={ref} tabIndex={-1} className="modal-in glass-pop relative max-h-[80vh] flex flex-col outline-none" style={{ width: 'min(100%, ' + width + 'px)', borderRadius: 14 }}>
          <div className="flex items-center justify-between px-4 py-3 border-b border-border shrink-0">
            <h3 className="text-[15px] font-semibold">{title}</h3>
            <button onClick={onClose} className="text-fg-subtle hover:text-fg cursor-pointer p-1 rounded" aria-label="Close dialog"><X size={16} /></button>
          </div>
          <div className="p-4 overflow-y-auto">{children}</div>
        </div>
      </div>
    </ShellPortal>
  )
}

export function Drawer({ open, onClose, title, children, width = 560, subtitle }: { open: boolean; onClose: () => void; title: ReactNode; children: ReactNode; width?: number; subtitle?: ReactNode }) {
  const ref = useDialogFocus(open)
  useEffect(() => {
    const fn = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    if (open) window.addEventListener('keydown', fn)
    return () => window.removeEventListener('keydown', fn)
  }, [open, onClose])
  if (!open) return null
  return (
    <ShellPortal>
      <div className="pointer-events-auto absolute inset-0 z-40" role="dialog" aria-modal="true">
        <div className="absolute inset-0 bg-black/40 fade-in" onClick={onClose} />
        <aside ref={ref} tabIndex={-1}
          className="drawer-in absolute right-0 top-0 bottom-0 border-l border-border shadow-2xl flex flex-col outline-none"
          style={{ width: 'min(100%, ' + width + 'px)', background: 'var(--panel)', borderTopLeftRadius: 14, borderBottomLeftRadius: 14 }}>
          <header className="px-4 py-3 border-b border-border flex items-start justify-between gap-2 shrink-0">
            <div className="min-w-0">
              <div className="text-[15px] font-semibold truncate">{title}</div>
              {subtitle && <div className="text-[12px] text-fg-muted mt-0.5">{subtitle}</div>}
            </div>
            <button onClick={onClose} className="text-fg-subtle hover:text-fg cursor-pointer mt-0.5 p-1 rounded" aria-label="Close panel"><X size={16} /></button>
          </header>
          <div className="flex-1 overflow-y-auto">{children}</div>
        </aside>
      </div>
    </ShellPortal>
  )
}

export function ConfirmDialog({ open, onClose, onConfirm, title, body, confirmLabel = 'Confirm', tone = 'primary', busy }: {
  open: boolean
  onClose: () => void
  onConfirm: () => void
  title: string
  body: ReactNode
  confirmLabel?: string
  tone?: 'primary' | 'danger'
  busy?: boolean
}) {
  return (
    <Modal open={open} onClose={onClose} title={title} width={440}>
      <div className="flex gap-3">
        {tone === 'danger' && (
          <span className="shrink-0 mt-0.5" style={{ color: 'var(--sev-warning-fg)' }}><AlertTriangle size={18} /></span>
        )}
        <div className="text-[13px] text-fg-muted leading-relaxed">{body}</div>
      </div>
      <div className="flex justify-end gap-2 mt-5">
        <button className="btn btn-secondary" onClick={onClose} disabled={busy}>Cancel</button>
        <button className={cn('btn', tone === 'danger' ? 'btn-danger' : 'btn-primary')} onClick={onConfirm} disabled={busy}>
          {busy ? 'Working…' : confirmLabel}
        </button>
      </div>
    </Modal>
  )
}

// ---- Forms ----------------------------------------------------------------------

export function Field({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
  return (
    <div className="mb-3">
      <label className="label">{label}</label>
      {children}
      {hint && <p className="text-[11px] text-fg-subtle mt-1">{hint}</p>}
    </div>
  )
}

// ---- States ---------------------------------------------------------------------

export function EmptyState({ icon, title, body }: { icon?: ReactNode; title: string; body?: string }) {
  return (
    <div className="flex flex-col items-center justify-center py-12 text-center px-4">
      {icon && <div className="text-fg-subtle/70 mb-3">{icon}</div>}
      <div className="text-[13px] font-medium text-fg-muted">{title}</div>
      {body && <div className="text-[12px] text-fg-subtle mt-1 max-w-[320px] leading-relaxed">{body}</div>}
    </div>
  )
}

export function Skeleton({ className, style }: { className?: string; style?: React.CSSProperties }) {
  return <div className={cn('skeleton', className)} style={style} aria-hidden="true" />
}

export function ErrorState({ title = 'Something went wrong', body, onRetry }: { title?: string; body?: string; onRetry?: () => void }) {
  return (
    <div className="flex flex-col items-center justify-center py-12 text-center px-4">
      <span className="mb-3" style={{ color: 'var(--sev-critical-fg)' }}><AlertTriangle size={20} /></span>
      <div className="text-[13px] font-medium text-fg-muted">{title}</div>
      {body && <div className="text-[12px] text-fg-subtle mt-1 max-w-[320px]">{body}</div>}
      {onRetry && <button className="btn btn-secondary btn-xs mt-4" onClick={onRetry}>Try again</button>}
    </div>
  )
}

// ---- Page structure -------------------------------------------------------------

/** Standard page header: 26px title, description, action area. */
export function PageHeader({ title, description, children, meta }: {
  title: string
  description?: string
  children?: ReactNode
  meta?: ReactNode
}) {
  return (
    <header className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3 mb-5">
      <div className="min-w-0">
        <h1 className="text-[26px] leading-8 font-semibold tracking-tight">{title}</h1>
        {description && <p className="text-[13px] text-fg-muted mt-1 max-w-[640px]">{description}</p>}
        {meta && <div className="mt-2">{meta}</div>}
      </div>
      {children && <div className="flex items-center gap-2 shrink-0 flex-wrap">{children}</div>}
    </header>
  )
}

/** Card section heading: 15px/600 per the typography scale. */
export function CardTitle({ title, sub, right }: { title: string; sub?: ReactNode; right?: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-3 mb-3">
      <div className="min-w-0">
        <h2 className="text-[15px] font-semibold leading-5">{title}</h2>
        {sub && <div className="text-[12px] text-fg-subtle mt-0.5">{sub}</div>}
      </div>
      {right && <div className="shrink-0">{right}</div>}
    </div>
  )
}

/** KPI metric card (§11): label, 30px value, inline delta pill, context. */
export function KpiCard({ label, value, sub, trend, status, onClick, loading }: {
  label: string
  value: ReactNode
  sub?: ReactNode
  trend?: { dir: 'up' | 'down'; text: string; tone?: 'success' | 'critical' }
  status?: { tone: Tone; label: string }
  onClick?: () => void
  loading?: boolean
}) {
  const interactive = !!onClick
  const trendTone: Tone = trend ? (trend.tone ?? (trend.dir === 'up' ? 'success' : 'critical')) : 'neutral'
  return (
    <div
      className={cn('card px-5 py-4 flex flex-col justify-between min-h-[104px]', interactive && 'cursor-pointer transition-colors hover:border-border-strong')}
      onClick={onClick}
      role={interactive ? 'link' : undefined}
      tabIndex={interactive ? 0 : undefined}
      onKeyDown={interactive ? (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onClick?.() } } : undefined}
      aria-label={interactive ? `${label}: view details` : undefined}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="text-[12px] font-medium text-fg-muted">{label}</span>
        {status && (
          <span className="inline-flex items-center gap-1.5 text-[11px] font-medium" style={{ color: toneFg(status.tone) }}>
            <span className="w-1.5 h-1.5 rounded-full" style={{ background: toneBg(status.tone) }} aria-hidden="true" />
            {status.label}
          </span>
        )}
      </div>
      {loading ? (
        <Skeleton style={{ height: 30, width: 72 }} className="my-1" />
      ) : (
        <div className="flex items-center gap-2 min-w-0">
          <span className="text-[30px] leading-9 font-semibold tracking-tight tabnum">{value}</span>
          {trend && (
            <span className="chip shrink-0" style={{
              background: `color-mix(in srgb, ${toneBg(trendTone)} 14%, transparent)`,
              color: toneFg(trendTone),
            }} aria-label={`${trend.dir === 'up' ? 'Up' : 'Down'} ${trend.text}`}>
              {trend.dir === 'up' ? '▲' : '▼'} {trend.text}
            </span>
          )}
        </div>
      )}
      {sub && <div className="text-[11.5px] text-fg-subtle truncate min-h-[16px]">{sub}</div>}
    </div>
  )
}

/** Legacy stat card - kept for pages not yet migrated to KpiCard. */
export function StatCard({ label, value, sub, trend, accent }: { label: string; value: ReactNode; sub?: string; trend?: { dir: 'up' | 'down'; text: string }; accent?: boolean }) {
  return (
    <div className="card px-4 py-3 flex flex-col justify-between min-h-[86px]">
      <div className="text-[11px] font-medium text-fg-muted uppercase tracking-wide">{label}</div>
      <div className="flex items-end justify-between gap-2">
        <div className={cn('text-[22px] font-semibold leading-7 tabnum', accent && 'text-accent')}>{value}</div>
        {trend && (
          <span className="text-[11px] font-medium tabnum" style={{ color: toneFg(trend.dir === 'up' ? 'success' : 'critical') }}>
            {trend.dir === 'up' ? '▲' : '▼'} {trend.text}
          </span>
        )}
      </div>
      {sub && <div className="text-[11px] text-fg-subtle">{sub}</div>}
    </div>
  )
}

export function Progress({ value, className, color }: { value: number; className?: string; color?: string }) {
  return (
    <div className={cn('h-1.5 rounded-full overflow-hidden', className)} style={{ background: 'var(--hover)' }}>
      <div className="h-full rounded-full transition-all" style={{ width: `${Math.min(100, Math.max(0, value))}%`, background: color ?? 'var(--accent)' }} />
    </div>
  )
}

export function Dot({ className, color, pulse }: { className?: string; color?: string; pulse?: boolean }) {
  return (
    <span
      className={cn('inline-block w-2 h-2 rounded-full shrink-0', pulse && 'animate-pulse', className)}
      style={color ? { background: color } : undefined}
    />
  )
}

export function KV({ k, v, mono }: { k: string; v: ReactNode; mono?: boolean }) {
  return (
    <div className="flex gap-4 py-1.5 border-b border-border/60 last:border-0">
      <span className="w-36 shrink-0 text-[12px] text-fg-subtle">{k}</span>
      <span className={cn('text-[13px] text-fg min-w-0 break-words', mono && 'font-mono text-[12px]')}>{v}</span>
    </div>
  )
}

export function useNow(intervalMs = 30_000) {
  const [now, setNow] = useState(Date.now())
  const ref = useRef<number | undefined>(undefined)
  useEffect(() => {
    ref.current = window.setInterval(() => setNow(Date.now()), intervalMs)
    return () => { if (ref.current) window.clearInterval(ref.current) }
  }, [intervalMs])
  return now
}

export function LogConsole({ lines, className }: { lines: string[]; className?: string }) {
  return (
    <pre className={cn('font-mono text-[11.5px] leading-[1.55] rounded-md p-3 overflow-x-auto whitespace-pre-wrap break-all', className)}
      style={{ background: 'var(--panel-2)', border: '1px solid var(--border)' }}>
      {lines.map((l, i) => {
        const isErr = /\b(ERROR|failed|timed out)\b/i.test(l)
        const isWarn = /\b(warn|retry|SIMULATION)\b/i.test(l)
        return (
          <div key={i} style={{ color: isErr ? 'var(--sev-critical-fg)' : isWarn ? 'var(--sev-pending-fg)' : 'var(--fg-muted)' }}>
            {l}
          </div>
        )
      })}
    </pre>
  )
}
