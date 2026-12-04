import {
  LayoutDashboard, Inbox, FolderKanban, ClipboardCheck, Play, Workflow, History,
  Plug, KeyRound, ChartColumn, FileText, Settings,
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'

export interface NavItem {
  to: string
  label: string
  icon: LucideIcon
  countKey?: 'approvals' | 'incidents'
  demoData?: boolean // page still reads the demo dataset
}

export const NAV: Array<{ section: string; items: NavItem[] }> = [
  {
    section: 'Operations',
    items: [
      { to: '/', label: 'Overview', icon: LayoutDashboard },
      { to: '/alerts', label: 'Alert Inbox', icon: Inbox },
      { to: '/incidents', label: 'Incidents', icon: FolderKanban, countKey: 'incidents' },
      { to: '/tasks', label: 'Tasks & Approvals', icon: ClipboardCheck, countKey: 'approvals' },
    ],
  },
  {
    section: 'Automation',
    items: [
      { to: '/playbooks', label: 'Playbooks', icon: Play },
      { to: '/builder', label: 'Workflow Builder', icon: Workflow },
      { to: '/executions', label: 'Execution History', icon: History },
    ],
  },
  {
    section: 'Intelligence',
    items: [
      { to: '/integrations', label: 'Integrations', icon: Plug },
      { to: '/vault', label: 'Credential Vault', icon: KeyRound },
    ],
  },
  {
    section: 'Insights',
    items: [
      { to: '/analytics', label: 'Analytics', icon: ChartColumn, demoData: true },
      { to: '/reports', label: 'Reports', icon: FileText },
    ],
  },
  {
    section: 'Administration',
    items: [
      { to: '/settings', label: 'Settings', icon: Settings },
    ],
  },
]

export function pageMeta(pathname: string): { title: string; demoData: boolean } {
  for (const g of NAV) {
    for (const item of g.items) {
      if (item.to === '/' ? pathname === '/' : pathname.startsWith(item.to)) {
        return { title: item.label, demoData: !!item.demoData }
      }
    }
  }
  if (pathname.startsWith('/incidents/')) return { title: 'Incident Detail', demoData: false }
  return { title: 'SOAR', demoData: false }
}
