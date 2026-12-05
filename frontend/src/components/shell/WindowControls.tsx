// Native-style window controls for the frameless desktop window
// (Phase 0: minimize / maximize / close via the Tauri window API).
// Rendered only when running inside the Tauri shell.
//
// Web-inert by construction: `getCurrentWindow()` reads Tauri internals and
// MUST NOT run at module scope - a plain browser would throw during module
// evaluation and blank the whole app (caught by the web smoke gate). Every
// call here is inside a component/handler, and the component itself is only
// mounted on desktop (Topbar renders it behind isDesktop()).
import { useEffect, useState } from 'react'
import { Minus, Square, Copy, X } from 'lucide-react'
import { getCurrentWindow } from '@tauri-apps/api/window'
import { cn } from '../../lib/utils'

export function WindowControls() {
  const [maximized, setMaximized] = useState(false)

  useEffect(() => {
    let alive = true
    const appWindow = getCurrentWindow()
    const sync = async () => {
      try {
        const m = await appWindow.isMaximized()
        if (alive) setMaximized(m)
      } catch { /* permission or teardown race - ignore */ }
    }
    void sync()
    const unlisten = appWindow.onResized(() => void sync())
    return () => { alive = false; void unlisten.then((fn) => fn()) }
  }, [])

  const btn = 'h-9 w-11 flex items-center justify-center text-fg-muted hover:text-fg transition-colors cursor-pointer'
  const win = () => getCurrentWindow()

  return (
    <div className="flex items-center h-full -mr-1 shrink-0" data-tauri-drag-region-exclude>
      <button
        className={cn(btn, 'hover:bg-hover')}
        onClick={() => void win().minimize()}
        aria-label="Minimize window"
      >
        <Minus size={14} />
      </button>
      <button
        className={cn(btn, 'hover:bg-hover')}
        onClick={() => void win().toggleMaximize()}
        aria-label={maximized ? 'Restore window' : 'Maximize window'}
      >
        {maximized ? <Copy size={12} className="-scale-x-100" /> : <Square size={11} />}
      </button>
      <button
        className={cn(btn, 'hover:bg-[color:var(--sev-critical)] hover:text-white')}
        onClick={() => void win().close()}
        aria-label="Close window"
      >
        <X size={15} />
      </button>
    </div>
  )
}
