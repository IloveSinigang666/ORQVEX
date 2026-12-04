// Builder catalog: server-driven node definitions exposed to the canvas via
// context, so the palette can never drift from what the engine can execute.
import { createContext, useContext } from 'react'
import {
  Webhook, Play, Siren, PlugZap, Search, GitBranch, Gauge, SlidersHorizontal,
  Shuffle, Braces, Copy, FolderPlus, Pencil, StickyNote, ListTodo,
  Bell, Ban, ShieldOff, Timer, Terminal, Variable, Inbox, type LucideIcon,
} from 'lucide-react'
import type { ServerNodeDef, ServerFieldDef } from '../../api/endpoints'

export interface CategoryMeta {
  label: string
  chip: string
  dot: string
  icon: LucideIcon
}

// Category colors come from the shared severity/tone tokens so the palette
// follows light/dark themes instead of hard-coded tailwind hues.
const TONE_CHIP: Record<string, string> = {
  critical: 'border-[color:var(--sev-critical-border)] bg-[color:var(--sev-critical-bg)] text-[color:var(--sev-critical-fg)]',
  warning: 'border-[color:var(--sev-warning-border)] bg-[color:var(--sev-warning-bg)] text-[color:var(--sev-warning-fg)]',
  pending: 'border-[color:var(--sev-pending-border)] bg-[color:var(--sev-pending-bg)] text-[color:var(--sev-pending-fg)]',
  info: 'border-[color:var(--sev-info-border)] bg-[color:var(--sev-info-bg)] text-[color:var(--sev-info-fg)]',
  success: 'border-[color:var(--sev-success-border)] bg-[color:var(--sev-success-bg)] text-[color:var(--sev-success-fg)]',
  neutral: 'border-[color:var(--sev-neutral-border)] bg-[color:var(--sev-neutral-bg)] text-[color:var(--sev-neutral-fg)]',
  accent: 'border-accent/30 bg-accent-soft text-accent',
}
const TONE_DOT: Record<string, string> = {
  critical: 'bg-[color:var(--sev-critical)]',
  warning: 'bg-[color:var(--sev-warning)]',
  pending: 'bg-[color:var(--sev-pending)]',
  info: 'bg-[color:var(--sev-info)]',
  success: 'bg-[color:var(--sev-success)]',
  neutral: 'bg-[color:var(--sev-neutral)]',
}

export const CATEGORIES: Record<string, CategoryMeta> = {
  trigger:    { label: 'Triggers',            chip: TONE_CHIP.accent, dot: 'bg-accent', icon: Play },
  collection: { label: 'Data collection',     chip: TONE_CHIP.info, dot: TONE_DOT.info, icon: Search },
  intel:      { label: 'Threat intelligence', chip: TONE_CHIP.success, dot: TONE_DOT.success, icon: Globe },
  condition:  { label: 'Conditions',          chip: TONE_CHIP.pending, dot: TONE_DOT.pending, icon: GitBranch },
  transform:  { label: 'Transformation',      chip: TONE_CHIP.neutral, dot: TONE_DOT.neutral, icon: Shuffle },
  incident:   { label: 'Incident management', chip: TONE_CHIP.critical, dot: TONE_DOT.critical, icon: FolderPlus },
  notify:     { label: 'Notifications',       chip: TONE_CHIP.success, dot: TONE_DOT.success, icon: Bell },
  approval:   { label: 'Human approvals',     chip: TONE_CHIP.warning, dot: TONE_DOT.warning, icon: Siren },
  response:   { label: 'Simulated response',  chip: TONE_CHIP.critical, dot: TONE_DOT.critical, icon: Ban },
  utility:    { label: 'Utility',             chip: TONE_CHIP.neutral, dot: TONE_DOT.neutral, icon: Terminal },
}

import { Globe } from 'lucide-react'

const CATEGORY_ORDER = [
  'trigger', 'collection', 'intel', 'condition', 'transform',
  'incident', 'notify', 'approval', 'response', 'utility',
] as const

// Per-type icon overrides (fallback: category icon).
const TYPE_ICON: Record<string, LucideIcon> = {
  'trigger.webhook': Webhook, 'trigger.manual': Play, 'trigger.alert': Siren, 'trigger.event': PlugZap,
  'trigger.schedule': Clock,
  'collect.alert_fetch': Inbox,
  'condition.if': GitBranch, 'condition.threshold': SlidersHorizontal, 'condition.severity_gte': Gauge,
  'transform.extract': Braces, 'transform.build_json': Braces, 'transform.dedupe': Copy,
  'incident.create': FolderPlus, 'incident.update': Pencil, 'incident.add_note': StickyNote,
  'incident.task': ListTodo, 'incident.link_alerts': Link2,
  'notify.in_app': Bell, 'notify.slack': Hash,
  'response.block_ip': Ban, 'response.isolate_host': ShieldOff,
  'util.log': Terminal, 'util.delay': Timer, 'util.set_var': Variable,
}

import { Clock, Link2, Hash } from 'lucide-react'

export interface BuilderCatalog {
  byType: Map<string, ServerNodeDef>
  groups: Array<{ category: string; label: string; items: ServerNodeDef[] }>
  iconFor: (type: string) => LucideIcon
  def: (type: string) => ServerNodeDef | undefined
}

export function buildCatalog(defs: ServerNodeDef[]): BuilderCatalog {
  const byType = new Map(defs.map((d) => [d.type, d]))
  const groups: BuilderCatalog['groups'] = []
  for (const cat of CATEGORY_ORDER) {
    const items = defs.filter((d) => d.category === cat)
    if (items.length === 0) continue
    groups.push({ category: cat, label: CATEGORIES[cat]?.label ?? cat, items })
  }
  return {
    byType,
    groups,
    iconFor: (type) => TYPE_ICON[type] ?? CATEGORIES[byType.get(type)?.category ?? 'utility']?.icon ?? Terminal,
    def: (type) => byType.get(type),
  }
}

export const CatalogContext = createContext<BuilderCatalog | null>(null)

export function useCatalog(): BuilderCatalog {
  const ctx = useContext(CatalogContext)
  if (!ctx) throw new Error('BuilderCatalogContext missing')
  return ctx
}

// defaultConfig seeds values from the server field definitions.
export function defaultConfig(def: ServerNodeDef): Record<string, unknown> {
  const cfg: Record<string, unknown> = {}
  for (const f of def.fields) {
    if (f.default !== undefined && f.default !== null) cfg[f.key] = f.default
  }
  return cfg
}

// summaryLines renders up to 3 compact config lines for the canvas node body.
export function summaryLines(def: ServerNodeDef, cfg: Record<string, unknown>): string[] {
  const out: string[] = []
  for (const f of def.fields) {
    const v = cfg[f.key]
    if (v === undefined || v === '' || v === null) continue
    if (f.type === 'textarea') {
      const s = String(v).replace(/\s+/g, ' ').trim()
      out.push(s.length > 64 ? s.slice(0, 61) + 'â€¦' : s)
    } else {
      out.push(`${f.label.toLowerCase().split(' (')[0]}: ${String(v).slice(0, 48)}`)
    }
    if (out.length >= 3) break
  }
  return out
}

export type { ServerFieldDef, ServerNodeDef }
