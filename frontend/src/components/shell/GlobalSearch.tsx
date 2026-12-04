import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Search, Siren, FolderKanban, Workflow, History } from 'lucide-react'
import { useUi } from '../../stores/ui'
import { fetchAlerts, fetchIncidents, fetchPlaybooks, fetchExecutions } from '../../api/endpoints'
import { SevBadge } from '../ui'
import { fmtRel } from '../../lib/utils'

interface Result { id: string; kind: string; title: string; sub: string; path: string; sev?: 'critical' | 'high' | 'medium' | 'low' | 'info' }

export function GlobalSearch() {
  const { searchOpen, setSearchOpen } = useUi()
  const [q, setQ] = useState('')
  const [sel, setSel] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)
  const navigate = useNavigate()

  // Live workspace data, fetched only while the palette is open.
  const alerts = useQuery({ queryKey: ['search', 'alerts'], queryFn: () => fetchAlerts({ limit: 100 }), enabled: searchOpen })
  const incidents = useQuery({ queryKey: ['search', 'incidents'], queryFn: () => fetchIncidents({ limit: 100 }), enabled: searchOpen })
  const playbooks = useQuery({ queryKey: ['search', 'playbooks'], queryFn: fetchPlaybooks, enabled: searchOpen })
  const executions = useQuery({ queryKey: ['search', 'executions'], queryFn: () => fetchExecutions({ limit: 100 }), enabled: searchOpen })

  useEffect(() => {
    const fn = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        useUi.getState().setSearchOpen(true)
      }
      if (e.key === 'Escape') setSearchOpen(false)
    }
    window.addEventListener('keydown', fn)
    return () => window.removeEventListener('keydown', fn)
  }, [setSearchOpen])

  useEffect(() => {
    if (searchOpen) { setQ(''); setSel(0); setTimeout(() => inputRef.current?.focus(), 30) }
  }, [searchOpen])

  const results = useMemo<Result[]>(() => {
    const term = q.trim().toLowerCase()
    const out: Result[] = []
    const match = (...parts: Array<string | undefined>) => term === '' || parts.some((p) => p?.toLowerCase().includes(term))
    for (const a of alerts.data?.items ?? []) {
      if (match(a.id, a.title, a.asset.hostname, a.source)) {
        out.push({ id: a.id, kind: 'Alert', title: `${a.id.slice(0, 8)} — ${a.title}`, sub: `${a.source} · ${a.asset.hostname ?? '—'} · ${fmtRel(a.receivedAt)}`, path: '/alerts', sev: a.severity })
      }
      if (out.length > 7) break
    }
    for (const i of incidents.data?.items ?? []) {
      if (match(i.ref, i.title, i.assignee)) out.push({ id: i.id, kind: 'Incident', title: `${i.ref} — ${i.title}`, sub: `${i.status} · ${i.assignee}`, path: `/incidents/${i.id}`, sev: i.severity })
      if (out.length > 13) break
    }
    for (const p of playbooks.data?.items ?? []) {
      if (match(p.name, p.category)) out.push({ id: p.id, kind: 'Playbook', title: p.name, sub: `v${p.version} · ${p.runs} runs · ${p.successRate.toFixed(0)}% success`, path: '/playbooks' })
      if (out.length > 18) break
    }
    for (const e of (executions.data?.items ?? []).slice(0, 60)) {
      if (match(e.id, e.playbookName)) out.push({ id: e.id, kind: 'Execution', title: `${e.id.slice(0, 8)} — ${e.playbookName}`, sub: `${e.status} · ${e.startedAt ? fmtRel(Date.parse(e.startedAt)) : 'queued'}`, path: '/executions' })
      if (out.length > 24) break
    }
    return out.slice(0, 24)
  }, [q, alerts.data, incidents.data, playbooks.data, executions.data])

  function go(r: Result) {
    setSearchOpen(false)
    navigate(r.path)
  }

  if (!searchOpen) return null

  const KIND_ICON: Record<string, typeof Siren> = { Alert: Siren, Incident: FolderKanban, Playbook: Workflow, Execution: History }

  return (
    <div className="absolute inset-0 z-[60] flex items-start justify-center pt-[12vh]" role="dialog" aria-modal="true" aria-label="Global search">
      <div className="absolute inset-0 bg-black/40 backdrop-blur-[2px] fade-in" onClick={() => setSearchOpen(false)} />
      <div className="modal-in glass-pop relative w-[560px] max-w-[92vw] rounded-xl overflow-hidden">
        <div className="flex items-center gap-2 px-3.5 border-b border-border">
          <Search size={15} className="text-fg-subtle shrink-0" />
          <input ref={inputRef} value={q} onChange={(e) => { setQ(e.target.value); setSel(0) }}
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown') { e.preventDefault(); setSel((s) => Math.min(s + 1, results.length - 1)) }
              if (e.key === 'ArrowUp') { e.preventDefault(); setSel((s) => Math.max(s - 1, 0)) }
              if (e.key === 'Enter' && results[sel]) go(results[sel])
            }}
            placeholder="Search alerts, incidents, playbooks, executions…"
            className="w-full bg-transparent py-3 text-[14px] outline-none placeholder:text-fg-subtle" />
          <kbd className="chip" style={{ border: '1px solid var(--border)', color: 'var(--fg-subtle)' }}>ESC</kbd>
        </div>
        <div className="max-h-[46vh] overflow-y-auto py-1.5" role="listbox">
          {results.length === 0 && (
            <div className="px-4 py-6 text-[13px] text-fg-subtle text-center">
              {alerts.isLoading ? 'Loading workspace data…' : `No results for “${q}”`}
            </div>
          )}
          {results.map((r, i) => {
            const Icon = KIND_ICON[r.kind] ?? Search
            return (
              <button key={`${r.kind}-${r.id}-${i}`} onClick={() => go(r)} onMouseEnter={() => setSel(i)}
                role="option" aria-selected={i === sel}
                className={`w-full flex items-center gap-3 px-3.5 py-2 text-left cursor-pointer transition-colors ${i === sel ? 'bg-hover' : ''}`}>
                <span className="text-fg-subtle"><Icon size={14} /></span>
                <span className="min-w-0 flex-1">
                  <span className="block text-[13px] font-medium truncate">{r.title}</span>
                  <span className="block text-[11px] text-fg-subtle truncate">{r.kind} · {r.sub}</span>
                </span>
                {r.sev && <SevBadge sev={r.sev} size="sm" />}
              </button>
            )
          })}
        </div>
        <div className="border-t border-border px-3.5 py-1.5 flex gap-4 text-[11px] text-fg-subtle">
          <span><kbd className="chip" style={{ border: '1px solid var(--border)' }}>↑↓</kbd> navigate</span>
          <span><kbd className="chip" style={{ border: '1px solid var(--border)' }}>↵</kbd> open</span>
          <span className="ml-auto">Live workspace data</span>
        </div>
      </div>
    </div>
  )
}
