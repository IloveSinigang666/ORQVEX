import { Handle, Position, type NodeProps, type Node } from '@xyflow/react'
import { CircleCheck, CircleX, LoaderCircle } from 'lucide-react'
import { useCatalog, CATEGORIES, summaryLines } from './catalog'
import { cn } from '../../lib/utils'

export type SimStatus = 'running' | 'succeeded' | 'failed' | 'skipped'

export interface FlowNodeData extends Record<string, unknown> {
  type: string       // server node type (registry key)
  label: string
  config: Record<string, unknown>
  status?: SimStatus | 'skipped'
}

export type FlowNode = Node<FlowNodeData, 'soar'>

export const CATEGORY_HEX: Record<string, string> = {
  trigger: 'var(--accent)', collection: 'var(--sev-info)', intel: 'var(--sev-success)', condition: 'var(--sev-pending)',
  transform: 'var(--sev-neutral)', incident: 'var(--sev-critical)', notify: 'var(--sev-success)', approval: 'var(--sev-warning)',
  response: 'var(--sev-critical)', utility: 'var(--sev-neutral)',
}

export const EDGE_COLOR = 'var(--border-strong)'

export function SoarNode({ id, data, selected }: NodeProps<FlowNode>) {
  const catalog = useCatalog()
  const def = catalog.def(data.type)
  if (!def) {
    return (
      <div className="w-[200px] rounded-[var(--radius-card)] border border-[color:var(--sev-critical-border)] bg-panel px-3 py-2 text-[11px] text-[color:var(--sev-critical-fg)]">
        Unknown node type: {data.type}
      </div>
    )
  }
  const cat = CATEGORIES[def.category] ?? CATEGORIES.utility
  const Icon = catalog.iconFor(data.type)
  const lines = summaryLines(def, data.config)

  return (
    <div className={cn(
      'w-[200px] rounded-[var(--radius-card)] border bg-panel',
      data.status === 'running' && 'node-running border-[color:var(--sev-info)]',
      data.status === 'succeeded' && 'border-[color:var(--sev-success)]',
      data.status === 'failed' && 'border-[color:var(--sev-critical)]',
      selected ? 'border-accent' : 'border-border',
      data.status === 'skipped' && 'opacity-50',
    )}>
      {def.inputs > 0 && <Handle type="target" position={Position.Left} />}

      <div className="flex items-center gap-2 px-2.5 pt-2 pb-1">
        <span className={cn('flex items-center justify-center w-6 h-6 rounded-md border shrink-0', cat.chip)}>
          <Icon size={13} />
        </span>
        <span className="text-[13px] font-semibold truncate flex-1" title={data.label}>{data.label}</span>
        {data.status === 'running' && <LoaderCircle size={13} className="text-[color:var(--sev-info-fg)] animate-spin shrink-0" />}
        {data.status === 'succeeded' && <CircleCheck size={13} className="text-[color:var(--sev-success-fg)] shrink-0" />}
        {data.status === 'failed' && <CircleX size={13} className="text-[color:var(--sev-critical-fg)] shrink-0" />}
      </div>

      <div className="px-2.5 pb-2 min-h-[14px] space-y-0.5">
        <div className="id-mono text-fg-subtle leading-4 truncate" title={`Node key: ${id}`}>{id}</div>
        {lines.map((l, i) => (
          <div key={i} className="text-[10.5px] leading-4 text-fg-subtle font-mono truncate" title={l}>{l}</div>
        ))}
      </div>

      {def.outputs === 2 ? (
        <>
          <span className="absolute right-3 text-[8.5px] font-mono text-fg-subtle pointer-events-none" style={{ top: '34%' }}>true</span>
          <span className="absolute right-3 text-[8.5px] font-mono text-fg-subtle pointer-events-none" style={{ top: '68%' }}>false</span>
          <Handle type="source" id="true" position={Position.Right} style={{ top: '38%' }} />
          <Handle type="source" id="false" position={Position.Right} style={{ top: '72%' }} />
        </>
      ) : def.outputs === 1 && <Handle type="source" position={Position.Right} />}
    </div>
  )
}
