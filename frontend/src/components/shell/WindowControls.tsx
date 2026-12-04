// Native-style window controls for the frameless desktop window
// (Phase 0: minimize / maximize / close via the Tauri window API).
// Rendered only when running inside the Tauri shell.
import { useEffect, useState } from 'react'
import { Minus, Square, Copy, X } from 'lucide-react'
import { getCurrentWindow } from '@tauri-apps/api/window'
import { cn } from '../../lib/utils'

const appWindow = getCurrentWindow()

export function WindowControls() {
  const [maximized, setMaximized] = useState(false)

  useEffect(() => {
    let alive = true
    const sync = async () => {
      try {
        const m = await appWindow.isMaximized()
        if (alive) setMaximized(m)
      } catch { /* permission or teardown race — ignore */ }
    }
    void sync()
    const unlisten = appWindow.onResized(() => void sync())
    return () => { alive = false; void unlisten.then((fn) => fn()) }
  }, [])

  const btn = 'h-9 w-11 flex items-center justify-center text-fg-muted hover:text-fg transition-colors cursor-pointer'

  return (
    <div className="flex items-center h-full -mr-1 shrink-0" data-tauri-drag-region-exclude>
      <button
        className={cn(btn, 'hover:bg-hover')}
        onClick={() => void appWindow.minimize()}
        aria-label="Minimize window"
      >
        <Minus size={14} />
      </button>
      <button
        className={cn(btn, 'hover:bg-hover')}
        onClick={() => void appWindow.toggleMaximize()}
        aria-label={maximized ? 'Restore window' : 'Maximize window'}
      >
        {maximized ? <Copy size={12} className="-scale-x-100" /> : <Square size={11} />}
      </button>
      <button
        className={cn(btn, 'hover:bg-[color:var(--sev-critical)] hover:text-white')}
        onClick={() => void appWindow.close()}
        aria-label="Close window"
      >
        <X size={15} />
      </button>
    </div>
  )
}
