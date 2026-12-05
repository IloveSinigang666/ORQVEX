import { Outlet } from 'react-router-dom'
import { CircleCheck, CircleAlert, Info, X } from 'lucide-react'
import { cn } from '../../lib/utils'
import { useUi } from '../../stores/ui'
import { Sidebar, MobileNav } from './Sidebar'
import { Topbar } from './Topbar'
import { GlobalSearch } from './GlobalSearch'

export function AppShell() {
  const { toasts, dismissToast, shellMaximized } = useUi()
  return (
    <div className={cn('app-shell', shellMaximized && 'maximized')}>
      <div className="app-screen">
        <Sidebar />
        <div className="flex-1 flex flex-col min-w-0">
          <Topbar />
          <main className="flex-1 overflow-y-auto overscroll-contain" id="main-scroll">
            <Outlet />
          </main>
        </div>

        {/* Overlay host: dialogs/drawers portal here so they stay inside the screen */}
        <div id="shell-overlay" className="absolute inset-0 z-40 pointer-events-none" />

        <MobileNav />
        <GlobalSearch />

        {/* Toasts */}
        <div className="absolute bottom-4 right-4 z-[70] flex flex-col gap-2 w-[340px] max-w-[calc(100%-32px)]" role="status" aria-live="polite">
          {toasts.map((t) => {
            const Icon = t.kind === 'error' ? CircleAlert : t.kind === 'info' ? Info : CircleCheck
            const color = t.kind === 'error' ? 'var(--sev-critical-fg)' : t.kind === 'info' ? 'var(--sev-info-fg)' : 'var(--sev-success-fg)'
            return (
              <div key={t.id} className="toast-in glass-pop rounded-lg px-3 py-2.5 flex items-start gap-2.5">
                <span className="mt-0.5 shrink-0" style={{ color }}>
                  <Icon size={15} />
                </span>
                <span className="text-[12.5px] leading-4 flex-1">{t.msg}</span>
                <button onClick={() => dismissToast(t.id)} className="text-fg-subtle hover:text-fg cursor-pointer shrink-0" aria-label="Dismiss notification">
                  <X size={13} />
                </button>
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}
