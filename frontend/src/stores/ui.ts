import { create } from 'zustand'
import { flushSync } from 'react-dom'
import { NOW, uid } from '../lib/utils'
import { NOTIFICATIONS } from '../mock/data'
import type { AppUser, NotificationItem } from '../mock/types'

export type Theme = 'dark' | 'light'
export interface Toast { id: string; msg: string; kind: 'success' | 'error' | 'info' }

interface UiState {
  theme: Theme
  sidebarCollapsed: boolean
  shellMaximized: boolean
  mobileNavOpen: boolean
  session: AppUser | null
  toasts: Toast[]
  notifications: NotificationItem[]
  searchOpen: boolean
  toggleTheme: (origin?: { x: number; y: number }) => void
  toggleSidebar: () => void
  toggleMaximized: () => void
  setMobileNav: (open: boolean) => void
  setSession: (user: AppUser) => void
  logout: () => void
  toast: (msg: string, kind?: Toast['kind']) => void
  dismissToast: (id: string) => void
  markAllRead: () => void
  markRead: (id: string) => void
  pushNotification: (n: Omit<NotificationItem, 'id' | 'ts' | 'read'>) => void
  setSearchOpen: (open: boolean) => void
}

function loadTheme(): Theme {
  try { return localStorage.getItem('soar-theme') === 'light' ? 'light' : 'dark' } catch { return 'dark' }
}

function applyTheme(t: Theme) {
  document.documentElement.classList.toggle('dark', t === 'dark')
  try { localStorage.setItem('soar-theme', t) } catch { /* ignore */ }
}

// One theme transition at a time: the snapshot is static, so a second toggle
// mid-animation would flip the live DOM while the screen still shows the old one.
let themeTransitioning = false

type ViewTransitionDoc = Document & {
  startViewTransition?: (cb: () => void) => { ready: Promise<void>; finished: Promise<void> }
}

export const useUi = create<UiState>()((set, get) => ({
  theme: loadTheme(),
  sidebarCollapsed: false,
  shellMaximized: false,
  mobileNavOpen: false,
  session: null,
  toasts: [],
  notifications: NOTIFICATIONS,
  searchOpen: false,

  toggleTheme: (origin) => {
    const next = get().theme === 'dark' ? 'light' : 'dark'
    const commit = () => {
      applyTheme(next)
      set({ theme: next })
    }
    const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    const doc = document as ViewTransitionDoc
    if (!doc.startViewTransition || reduceMotion) { commit(); return }
    if (themeTransitioning) return

    themeTransitioning = true
    try {
      const transition = doc.startViewTransition(() => flushSync(commit))
      // `finished` can resolve before the clip-path reveal ends, so hold the
      // lock for the animation's full duration.
      window.setTimeout(() => { themeTransitioning = false }, 500)
      void transition.ready.then(() => {
        const x = origin?.x ?? window.innerWidth / 2
        const y = origin?.y ?? window.innerHeight / 2
        const radius = Math.hypot(
          Math.max(x, window.innerWidth - x),
          Math.max(y, window.innerHeight - y),
        )
        try {
          document.documentElement.animate(
            { clipPath: [`circle(0px at ${x}px ${y}px)`, `circle(${radius}px at ${x}px ${y}px)`] },
            { duration: 450, easing: 'cubic-bezier(0.4, 0, 0.2, 1)', pseudoElement: '::view-transition-new(root)' },
          )
        } catch { /* older engine without pseudoElement support */ }
      }).catch(() => {})
    } catch {
      themeTransitioning = false
      commit()
    }
  },

  toggleSidebar: () => set((s) => ({ sidebarCollapsed: !s.sidebarCollapsed })),

  toggleMaximized: () => set((s) => ({ shellMaximized: !s.shellMaximized })),

  setMobileNav: (open) => set({ mobileNavOpen: open }),

  setSession: (user) => set({ session: user }),

  logout: () => set({ session: null }),

  toast: (msg, kind = 'success') => {
    const id = uid('toast')
    set((s) => ({ toasts: [...s.toasts, { id, msg, kind }] }))
    setTimeout(() => get().dismissToast(id), 4200)
  },

  dismissToast: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),

  markAllRead: () => set((s) => ({ notifications: s.notifications.map((n) => ({ ...n, read: true })) })),

  markRead: (id) => set((s) => ({ notifications: s.notifications.map((n) => (n.id === id ? { ...n, read: true } : n)) })),

  pushNotification: (n) => set((s) => ({
    notifications: [{ ...n, id: uid('ntf'), ts: NOW, read: false }, ...s.notifications].slice(0, 30),
  })),

  setSearchOpen: (open) => set({ searchOpen: open }),
}))

// Re-apply persisted theme on module load (in case index.html script missed).
applyTheme(loadTheme())
