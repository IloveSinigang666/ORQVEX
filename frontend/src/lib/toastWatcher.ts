// OS toast watcher (desktop): polls the notifications feed and surfaces new
// unread items as Windows toasts while the window is hidden or unfocused —
// the "something important happened" path from the product mission.
// Approvals always toast (they block a run); everything else toasts when
// the user is not looking at the window.
import { useEffect, useRef } from 'react'
import {
  isPermissionGranted, requestPermission, sendNotification,
} from '@tauri-apps/plugin-notification'
import { isDocumentVisible } from './visibility'

export interface WatchedNotification {
  id: string
  title: string
  body: string
  kind: string
  read: boolean
  ts: number
}

export function useToastWatcher(items: WatchedNotification[] | undefined, enabled: boolean) {
  const seen = useRef<Set<string>>(new Set())
  const primed = useRef(false)

  useEffect(() => {
    if (!enabled) return
    let cancelled = false

    async function ensurePermission(): Promise<boolean> {
      if (await isPermissionGranted()) return true
      const granted = (await requestPermission()) === 'granted'
      return granted
    }

    void (async () => {
      if (!(await ensurePermission())) return
      if (cancelled) return
      for (const n of items ?? []) {
        if (primed.current && !seen.current.has(n.id) && !n.read) {
          const important = n.kind === 'approval' || n.kind === 'incident'
          if (important || !isDocumentVisible()) {
            try {
              sendNotification({ title: n.title, body: n.body })
            } catch { /* toast failure must never break the UI */ }
          }
        }
        seen.current.add(n.id)
      }
      primed.current = true
    })()

    return () => { cancelled = true }
  }, [items, enabled])
}
