import { useState, useRef, useEffect } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import {
  Search, Bell, Moon, Sun, LogOut, ShieldCheck, CircleAlert, CircleCheck, History,
  Menu, Maximize2, Minimize2, Circle, Database, ChevronDown,
} from 'lucide-react'
import { cn, fmtRel } from '../../lib/utils'
import { useUi } from '../../stores/ui'
import { logout as apiLogout } from '../../api/endpoints'
import { isDesktop } from '../../api/transport'
import { WindowControls } from './WindowControls'
import { pageMeta } from './nav'

export function Topbar() {
  const { theme, toggleTheme, searchOpen, setSearchOpen, notifications, markAllRead, markRead, session, logout, toggleMaximized, shellMaximized, setMobileNav } = useUi()
  const [bellOpen, setBellOpen] = useState(false)
  const [userOpen, setUserOpen] = useState(false)
  const location = useLocation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const bellRef = useRef<HTMLDivElement>(null)
  const userRef = useRef<HTMLDivElement>(null)

  async function handleLogout() {
    try { await apiLogout() } catch { /* session may already be gone */ }
    queryClient.clear()
    logout()
    navigate('/')
  }

  const { title, demoData } = pageMeta(location.pathname)
  const unread = notifications.filter((n) => !n.read).length

  useEffect(() => {
    const fn = (e: MouseEvent) => {
      if (bellRef.current && !bellRef.current.contains(e.target as Node)) setBellOpen(false)
      if (userRef.current && !userRef.current.contains(e.target as Node)) setUserOpen(false)
    }
    document.addEventListener('mousedown', fn)
    return () => document.removeEventListener('mousedown', fn)
  }, [])

  // Close popovers on route change.
  useEffect(() => { setBellOpen(false); setUserOpen(false) }, [location.pathname])

  const KIND_ICON = { approval: CircleAlert, execution: History, incident: ShieldCheck, system: CircleCheck }

  return (
    <header data-tauri-drag-region className="h-14 shrink-0 glass-bar border-b border-border flex items-center gap-2 px-3 sm:px-4 relative z-30">
      {/* mobile nav trigger */}
      <button onClick={() => setMobileNav(true)}
        className="md:hidden p-2 -ml-1 rounded-md text-fg-muted hover:text-fg hover:bg-hover cursor-pointer" aria-label="Open navigation">
        <Menu size={16} />
      </button>

      {/* breadcrumb */}
      <div className="flex items-center gap-1.5 min-w-0 shrink-0" aria-label="Breadcrumb">
        <span className="text-[13px] text-fg-subtle hidden sm:inline">SOAR</span>
        <span className="text-fg-subtle/60 hidden sm:inline" aria-hidden="true">/</span>
        <h1 className="text-[13.5px] font-semibold truncate">{title}</h1>
      </div>

      {/* global search */}
      <button onClick={() => setSearchOpen(!searchOpen)}
        aria-label="Global search (Ctrl+K)" aria-keyshortcuts="Control+K"
        className="ml-2 hidden sm:flex items-center gap-2 h-8 pl-3 pr-2 text-[12.5px] text-fg-subtle hover:text-fg-muted transition-colors cursor-pointer w-52 lg:w-60"
        style={{ borderRadius: 'var(--radius-pill)', background: 'var(--hover)', border: '1px solid var(--border)' }}>
        <Search size={13} />
        <span className="flex-1 text-left">Search…</span>
        <kbd className="flex items-center gap-0.5 text-[10px] font-mono text-fg-subtle border border-border rounded px-1 py-px">Ctrl K</kbd>
      </button>
      <button onClick={() => setSearchOpen(true)}
        className="sm:hidden p-2 rounded-full text-fg-muted hover:text-fg hover:bg-hover cursor-pointer" aria-label="Search">
        <Search size={16} />
      </button>

      <div className="ml-auto flex items-center gap-0.5 sm:gap-1">
        {/* environment indicator */}
        {demoData ? (
          <span className="chip mr-1 hidden md:inline-flex" title="This page displays the demo dataset"
            style={{ background: 'var(--sev-pending-bg)', color: 'var(--sev-pending-fg)', border: '1px solid var(--sev-pending-border)' }}>
            <Database size={11} /> Demo data
          </span>
        ) : (
          <span className="chip mr-1 hidden md:inline-flex" title="Connected to the live SOAR API"
            style={{ background: 'var(--sev-success-bg)', color: 'var(--sev-success-fg)', border: '1px solid var(--sev-success-border)' }}>
            <Circle size={7} fill="currentColor" strokeWidth={0} /> Live
          </span>
        )}

        <button onClick={toggleMaximized} className="p-2 rounded-full text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer hidden sm:block"
          aria-label={shellMaximized ? 'Restore window size' : 'Maximize window'} aria-pressed={shellMaximized}>
          {shellMaximized ? <Minimize2 size={15} /> : <Maximize2 size={15} />}
        </button>

        <button onClick={(e) => toggleTheme({ x: e.clientX, y: e.clientY })} className="p-2 rounded-full text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
          aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}>
          {theme === 'dark' ? <Sun size={15} /> : <Moon size={15} />}
        </button>

        <div className="relative" ref={bellRef}>
          <button onClick={() => setBellOpen((o) => !o)}
            className="relative p-2 rounded-full text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
            aria-label={`Notifications${unread > 0 ? ` (${unread} unread)` : ''}`} aria-expanded={bellOpen}>
            <Bell size={15} />
            {unread > 0 && <span className="absolute top-0.5 right-0.5 min-w-[15px] h-[15px] px-0.5 rounded-full text-[9px] font-semibold flex items-center justify-center tabnum"
              style={{ background: 'var(--sev-critical)', color: '#fff' }}>{unread}</span>}
          </button>
          {bellOpen && (
            <div className="modal-in glass-pop absolute right-0 top-11 w-[340px] rounded-lg z-50 overflow-hidden">
              <div className="flex items-center justify-between px-3 py-2.5 border-b border-border">
                <span className="text-[13px] font-semibold">Notifications</span>
                <button onClick={markAllRead} className="text-[11.5px] hover:underline cursor-pointer" style={{ color: 'var(--accent)' }}>Mark all read</button>
              </div>
              <div className="max-h-[320px] overflow-y-auto">
                {notifications.map((n) => {
                  const Icon = KIND_ICON[n.kind]
                  return (
                    <button key={n.id} onClick={() => markRead(n.id)}
                      className={cn('w-full flex gap-2.5 px-3 py-2.5 text-left hover:bg-hover transition-colors cursor-pointer border-b border-border/60 last:border-0', !n.read && 'bg-accent-soft/40')}>
                      <span className={cn('mt-0.5 shrink-0', n.kind === 'approval' ? 'text-[color:var(--sev-warning-fg)]' : n.kind === 'incident' ? 'text-[color:var(--sev-critical-fg)]' : 'text-fg-subtle')}><Icon size={14} /></span>
                      <span className="min-w-0">
                        <span className={cn('block text-[12.5px]', n.read ? 'text-fg-muted' : 'font-medium')}>{n.title}</span>
                        <span className="block text-[11.5px] text-fg-subtle leading-4">{n.body}</span>
                        <span className="block text-[10px] text-fg-subtle mt-0.5">{fmtRel(n.ts)}</span>
                      </span>
                      {!n.read && <span className="w-1.5 h-1.5 rounded-full mt-1.5 shrink-0" style={{ background: 'var(--accent)' }} aria-label="Unread" />}
                    </button>
                  )
                })}
              </div>
            </div>
          )}
        </div>

        <div className="relative" ref={userRef}>
          <button onClick={() => setUserOpen((o) => !o)} aria-expanded={userOpen} aria-label="Account menu"
            className="flex items-center gap-2 pl-1 pr-2.5 py-1 transition-colors cursor-pointer hover:bg-hover"
            style={{ borderRadius: 'var(--radius-pill)', border: '1px solid var(--border)' }}>
            <span className="flex items-center justify-center rounded-full text-[10px] font-semibold shrink-0"
              style={{ width: 24, height: 24, background: 'var(--accent-soft)', color: 'var(--accent)' }}>
              {session?.name.split(' ').map((p) => p[0]).slice(0, 2).join('') ?? '—'}
            </span>
            <span className="hidden lg:block text-left leading-tight">
              <span className="block text-[12px] font-medium">{session?.name.split(' ')[0]}</span>
              <span className="block text-[10px] text-fg-subtle capitalize">{session?.role}</span>
            </span>
            <ChevronDown size={12} className="text-fg-subtle hidden lg:block" />
          </button>
          {userOpen && session && (
            <div className="modal-in glass-pop absolute right-0 top-11 w-[220px] rounded-lg z-50 py-1">
              <div className="px-3 py-2.5 border-b border-border">
                <div className="text-[13px] font-medium">{session.name}</div>
                <div className="text-[11px] text-fg-subtle truncate">{session.email}</div>
                <div className="chip mt-1.5 capitalize" style={{ background: 'var(--accent-soft)', color: 'var(--accent)' }}>{session.role}</div>
              </div>
              <button onClick={() => { setUserOpen(false); navigate('/settings') }} className="w-full flex items-center gap-2 px-3 py-1.5 text-[13px] text-fg-muted hover:text-fg hover:bg-hover cursor-pointer">
                <ShieldCheck size={13} /> Profile & settings
              </button>
              <button onClick={handleLogout} className="w-full flex items-center gap-2 px-3 py-1.5 text-[13px] hover:bg-hover cursor-pointer" style={{ color: 'var(--sev-critical-fg)' }}>
                <LogOut size={13} /> Sign out
              </button>
            </div>
          )}
        </div>

        {isDesktop() && <WindowControls />}
      </div>
    </header>
  )
}
