import { useMemo, useState, type ReactNode } from 'react'
import { ChevronDown, ChevronUp, ChevronsUpDown } from 'lucide-react'
import { cn } from '../lib/utils'
import { EmptyState } from './ui'

export interface Column<T> {
  key: string
  header: ReactNode
  render?: (row: T) => ReactNode
  className?: string
  headerClassName?: string
  sort?: (a: T, b: T) => number
  width?: string
}

export function DataTable<T extends { id: string }>({
  columns, rows, rowKey, onRowClick, empty, dense, initialSortKey, initialSortDir = 'asc',
}: {
  columns: Column<T>[]
  rows: T[]
  rowKey?: (row: T) => string
  onRowClick?: (row: T) => void
  empty?: ReactNode
  dense?: boolean
  initialSortKey?: string
  initialSortDir?: 'asc' | 'desc'
}) {
  const [sortKey, setSortKey] = useState<string | undefined>(initialSortKey)
  const [dir, setDir] = useState<'asc' | 'desc'>(initialSortDir)

  const sorted = useMemo(() => {
    if (!sortKey) return rows
    const col = columns.find((c) => c.key === sortKey)
    if (!col?.sort) return rows
    const cmp = col.sort
    const mul = dir === 'asc' ? 1 : -1
    return [...rows].sort((a, b) => cmp(a, b) * mul)
  }, [rows, sortKey, dir, columns])

  function toggleSort(col: Column<T>) {
    if (!col.sort) return
    if (sortKey === col.key) setDir((d) => (d === 'asc' ? 'desc' : 'asc'))
    else { setSortKey(col.key); setDir('asc') }
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse">
        <thead>
          <tr className="border-b border-border">
            {columns.map((c) => {
              const isSorted = c.sort && sortKey === c.key
              return (
                <th key={c.key} style={{ width: c.width }}
                  aria-sort={isSorted ? (dir === 'asc' ? 'ascending' : 'descending') : c.sort ? 'none' : undefined}
                  className={cn('th', c.headerClassName)}>
                  {c.sort ? (
                    <button onClick={() => toggleSort(c)}
                      className={cn('inline-flex items-center gap-1 cursor-pointer hover:text-fg-muted transition-colors font-semibold',
                        isSorted && 'text-fg-muted')}>
                      {c.header}
                      {isSorted
                        ? (dir === 'asc' ? <ChevronUp size={12} aria-hidden="true" /> : <ChevronDown size={12} aria-hidden="true" />)
                        : <ChevronsUpDown size={11} className="opacity-0 group-hover/th:opacity-0" aria-hidden="true" />}
                    </button>
                  ) : (
                    <span className="inline-flex items-center gap-1">{c.header}</span>
                  )}
                </th>
              )
            })}
          </tr>
        </thead>
        <tbody>
          {sorted.length === 0 ? (
            <tr><td colSpan={columns.length}>{empty ?? <EmptyState title="Nothing to show" />}</td></tr>
          ) : sorted.map((row) => (
            <tr key={rowKey ? rowKey(row) : row.id}
              className={cn('border-b border-border/60 last:border-0 transition-colors', onRowClick && 'tr-hover cursor-pointer')}
              onClick={onRowClick ? () => onRowClick(row) : undefined}
              tabIndex={onRowClick ? 0 : undefined}
              onKeyDown={onRowClick ? (e) => { if (e.key === 'Enter') onRowClick(row) } : undefined}>
              {columns.map((c) => (
                <td key={c.key} className={cn('td', dense ? 'py-2' : 'py-3', c.className)}>
                  {c.render ? c.render(row) : String((row as Record<string, unknown>)[c.key] ?? '')}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
