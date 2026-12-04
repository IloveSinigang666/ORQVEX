import { NavLink, useLocation } from 'react-router-dom'
import { PanelLeftClose, Shield, X } from 'lucide-react'
import { cn } from '../../lib/utils'
import { useUi } from '../../stores/ui'
import { useData } from '../../stores/data'
import { NAV, type NavItem } from './nav'

function useCounts(): Record<string, number> {
  const { incidents, approvals } = useData()
  const openIncidents = incidents.filter((i) => i.status !== 'closed').length
  const pendingApprovals = approvals.length
  return { incidents: openIncidents, approvals: pendingApprovals }
}

function NavList({ collapsed, onNavigate }: { collapsed: boolean; onNavigate?: () => void }) {
  const counts = useCounts()
  const location = useLocation()

  return (
    <nav className="flex-1 overflow-y-auto overflow-x-hidden py-2" aria-label="Primary">
      {NAV.map((group) => (
        <div key={group.section} className="mb-1">
          {!collapsed && (
            <div className="px-3 pt-2.5 pb-1 text-[11px] font-semibold uppercase tracking-[0.08em] text-fg-subtle">
              {group.section}
            </div>
          )}
          {collapsed && <div className="mx-3 my-2 border-t border-border" role="presentation" />}
          {group.items.map((item) => (
            <NavItemButton key={item.to} item={item} collapsed={collapsed}
              active={item.to === '/' ? location.pathname === '/' : location.pathname.startsWith(item.to)}
              count={item.countKey ? counts[item.countKey] : undefined}
              onNavigate={onNavigate} />
          ))}
        </div>
      ))}
    </nav>
  )
}

function NavItemButton({ item, collapsed, active, count, onNavigate }: {
  item: NavItem
  collapsed: boolean
  active: boolean
  count?: number
  onNavigate?: () => void
}) {
  return (
    <NavLink
      to={item.to}
      onClick={onNavigate}
      aria-current={active ? 'page' : undefined}
      className={cn(
        'group relative flex items-center gap-2.5 rounded-lg text-[13px] font-medium transition-colors duration-150',
        collapsed ? 'mx-auto w-9 h-9 justify-center px-0 my-0.5' : 'mx-2 px-2 h-8',
        active ? 'bg-accent-soft text-accent' : 'text-fg-muted hover:text-fg hover:bg-hover',
      )}
    >
      <item.icon size={16} className="shrink-0" strokeWidth={active ? 2.2 : 2} />
      {!collapsed && <span className="flex-1 truncate">{item.label}</span>}
      {!collapsed && count !== undefined && count > 0 && (
        <span className="tabnum text-[10px] font-semibold rounded-full px-1.5 min-w-[18px] h-[15px] flex items-center justify-center"
          style={item.countKey === 'approvals'
            ? { background: 'var(--sev-warning-bg)', color: 'var(--sev-warning-fg)' }
            : { background: 'var(--sev-critical-bg)', color: 'var(--sev-critical-fg)' }}>
          {count}
        </span>
      )}
      {collapsed && <span className="nav-tooltip">{item.label}</span>}
    </NavLink>
  )
}

function Brand({ collapsed }: { collapsed: boolean }) {
  return (
    <div className={cn('flex items-center gap-2.5 h-14 shrink-0 border-b border-border', collapsed ? 'justify-center px-0' : 'px-4')}>
      <span className="flex items-center justify-center w-7 h-7 rounded-lg shrink-0"
        style={{ background: 'var(--accent)', color: 'var(--accent-fg)' }}>
        <Shield size={14} strokeWidth={2.2} />
      </span>
      {!collapsed && (
        <div className="min-w-0">
          <div className="text-[13px] font-semibold leading-4 tracking-tight">SOAR</div>
          <div className="text-[10.5px] text-fg-subtle leading-3.5 truncate">Orchestration Platform</div>
        </div>
      )}
    </div>
  )
}

/** Desktop sidebar: fixed rail inside the shell, collapsible to 64px. */
export function Sidebar() {
  const { sidebarCollapsed, toggleSidebar, session } = useUi()

  return (
    <aside className={cn(
      'hidden md:flex flex-col shrink-0 glass-bar border-r border-border',
      'transition-[width] duration-200 ease-out',
      sidebarCollapsed ? 'w-16' : 'w-56',
    )}>
      <Brand collapsed={sidebarCollapsed} />
      <NavList collapsed={sidebarCollapsed} />

      <div className="border-t border-border p-2 space-y-0.5">
        {!sidebarCollapsed && session && (
          <div className="flex items-center gap-2.5 px-2 py-1.5">
            <span className="flex items-center justify-center w-7 h-7 rounded-full shrink-0 text-[10px] font-semibold"
              style={{ background: 'var(--accent-soft)', color: 'var(--accent)' }}>
              {session.name.split(' ').map((p) => p[0]).slice(0, 2).join('')}
            </span>
            <div className="min-w-0">
              <div className="text-[12px] font-medium truncate leading-4">{session.name}</div>
              <div className="text-[10.5px] text-fg-subtle capitalize leading-3.5">{session.role}</div>
            </div>
          </div>
        )}
        {sidebarCollapsed && session && (
          <div className="group relative flex justify-center py-1">
            <span className="flex items-center justify-center w-7 h-7 rounded-full text-[10px] font-semibold"
              style={{ background: 'var(--accent-soft)', color: 'var(--accent)' }}>
              {session.name.split(' ').map((p) => p[0]).slice(0, 2).join('')}
            </span>
            <span className="nav-tooltip">{session.name}</span>
          </div>
        )}
        <button onClick={toggleSidebar}
          className={cn('flex items-center gap-2.5 h-8 rounded-lg text-[12px] text-fg-subtle hover:text-fg hover:bg-hover transition-colors cursor-pointer w-full',
            sidebarCollapsed ? 'justify-center' : 'px-2')}
          aria-label={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
          aria-expanded={!sidebarCollapsed}>
          <PanelLeftClose size={15} className={cn('shrink-0 transition-transform duration-200', sidebarCollapsed && 'rotate-180')} />
          {!sidebarCollapsed && <span>Collapse</span>}
        </button>
      </div>
    </aside>
  )
}

/** Mobile navigation drawer (<768px): overlay from the left. */
export function MobileNav() {
  const { mobileNavOpen, setMobileNav, session } = useUi()
  if (!mobileNavOpen) return null
  return (
    <div className="fixed inset-0 z-40 md:hidden" role="dialog" aria-modal="true" aria-label="Navigation">
      <div className="absolute inset-0 bg-black/40 fade-in" onClick={() => setMobileNav(false)} />
      <div className="drawer-in absolute left-0 top-0 bottom-0 w-64 flex flex-col shadow-2xl"
        style={{ background: 'var(--panel)' }}>
        <div className="flex items-center justify-between pr-2">
          <Brand collapsed={false} />
          <button onClick={() => setMobileNav(false)} className="p-2 text-fg-subtle hover:text-fg cursor-pointer" aria-label="Close navigation">
            <X size={16} />
          </button>
        </div>
        <NavList collapsed={false} onNavigate={() => setMobileNav(false)} />
        {session && (
          <div className="border-t border-border p-3 flex items-center gap-2.5">
            <span className="flex items-center justify-center w-7 h-7 rounded-full text-[10px] font-semibold"
              style={{ background: 'var(--accent-soft)', color: 'var(--accent)' }}>
              {session.name.split(' ').map((p) => p[0]).slice(0, 2).join('')}
            </span>
            <div className="min-w-0">
              <div className="text-[12px] font-medium truncate leading-4">{session.name}</div>
              <div className="text-[10.5px] text-fg-subtle capitalize leading-3.5">{session.role}</div>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
