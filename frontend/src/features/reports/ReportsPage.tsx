import { useState, type ReactNode } from 'react'
import { FileText, Download, Play, Clock, ShieldCheck, Activity, History } from 'lucide-react'
import { useUi } from '../../stores/ui'
import { fetchReport } from '../../api/endpoints'
import { fmtDateTime } from '../../lib/utils'
import { exportText } from '../../lib/export'
import { PageHeader, CardTitle, Skeleton } from '../../components/ui'

interface ReportItem { id: string; type: string; title: string; ts: number; sizeKb: number }

const REPORT_TYPES = [
  { id: 'automation', title: 'Automation effectiveness', desc: 'Live 30-day window: run volume, success rate, estimated hours saved, incidents opened.', icon: Clock, tone: { color: 'var(--accent)', borderColor: 'color-mix(in srgb, var(--accent) 30%, transparent)', background: 'var(--accent-soft)' } },
  { id: 'integration-health', title: 'Integration health report', desc: 'Live table: every connector with mode, health, latency, and 24h call/error counts.', icon: ShieldCheck, tone: { color: 'var(--sev-success-fg)', borderColor: 'var(--sev-success-border)', background: 'var(--sev-success-bg)' } },
  { id: 'executions', title: 'Execution report', desc: 'Per-playbook run volume, completions, failures and average durations from the DAG engine.', icon: Activity, tone: { color: 'var(--sev-info-fg)', borderColor: 'var(--sev-info-border)', background: 'var(--sev-info-bg)' } },
  { id: 'incident', title: 'Incident reports', desc: 'Per-case markdown reports live in each incident workspace (timeline, tasks, notes).', icon: FileText, tone: { color: 'var(--sev-critical-fg)', borderColor: 'var(--sev-critical-border)', background: 'var(--sev-critical-bg)' } },
]

export function ReportsPage() {
  const { toast } = useUi()
  const [items, setItems] = useState<ReportItem[]>([])
  const [generating, setGenerating] = useState<string | null>(null)
  const [preview, setPreview] = useState<{ type: string; title: string; md: string } | null>(null)
  const [previewLoading, setPreviewLoading] = useState(false)

  async function generate(type: string) {
    setGenerating(type)
    setPreviewLoading(true)
    try {
      const md = await fetchReport(type)
      const title = (md.match(/^# (.+)$/m)?.[1] ?? type)
      const item: ReportItem = { id: `${type}-${Date.now()}`, type, title, ts: Date.now(), sizeKb: Math.round((md.length / 1024) * 10) / 10 || 1 }
      setItems((l) => [item, ...l])
      setPreview({ type, title, md })
      toast(`${title} generated from live data (${item.sizeKb} KB)`)
      const saved = await exportText(`${type}-report.md`, md, 'text/markdown')
      if (saved) toast(`Saved to ${saved}`)
    } catch (err) {
      toast(err instanceof Error ? err.message : 'report generation failed', 'error')
    } finally {
      setGenerating(null)
      setPreviewLoading(false)
    }
  }

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Reports"
        description="Generated server-side from live platform data and downloaded as Markdown. PDF rendering arrives in Phase 6."
      />

      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        {REPORT_TYPES.map((r) => (
          <div key={r.id} className="card p-4 flex gap-3">
            <span className="flex items-center justify-center w-9 h-9 rounded-md border shrink-0" style={r.tone}><r.icon size={17} /></span>
            <div className="min-w-0 flex-1">
              <h3 className="text-[13px] font-semibold">{r.title}</h3>
              <p className="text-[11.5px] text-fg-muted leading-4 mt-1 mb-2.5">{r.desc}</p>
              {r.id !== 'incident' && (
                <button className="btn btn-xs btn-primary" disabled={generating === r.id} onClick={() => generate(r.id)}>
                  <Play size={12} className={generating === r.id ? 'animate-pulse' : ''} /> {generating === r.id ? 'Generating...' : 'Generate & download'}
                </button>
              )}
            </div>
          </div>
        ))}
      </div>

      {(preview || previewLoading) && (
        <section className="space-y-3">
          <CardTitle
            title={preview?.title ?? 'Report preview'}
            sub="Rendered from the generated Markdown - download for the canonical file."
            right={
              <button className="btn btn-xs btn-secondary" disabled={!preview}
                onClick={async () => { if (preview) { const saved = await exportText(`${preview.type}-report.md`, preview.md, 'text/markdown'); if (saved) toast(`Saved to ${saved}`) } }}>
                <Download size={12} /> Download .md
              </button>
            }
          />
          <div className="card p-5 text-[13px] leading-relaxed text-fg min-h-[80px]">
            {previewLoading ? (
              <div className="space-y-2.5" aria-hidden="true">
                <Skeleton className="h-5 w-1/3" />
                <Skeleton className="h-3.5 w-full" />
                <Skeleton className="h-3.5 w-11/12" />
                <Skeleton className="h-3.5 w-4/5" />
                <Skeleton className="h-16 w-full" />
              </div>
            ) : preview ? (
              <MarkdownView md={preview.md} />
            ) : null}
          </div>
        </section>
      )}

      <CardTitle title="Generated this session" />
      <div className="card">
        <table className="w-full">
          <thead><tr className="border-b border-border">
            <th className="th">Report</th><th className="th">Type</th><th className="th">Generated</th><th className="th">Size</th><th className="th"></th>
          </tr></thead>
          <tbody>
            {items.map((r) => (
              <tr key={r.id} className="border-b border-border/50 last:border-0">
                <td className="td font-medium">{r.title}</td>
                <td className="td"><span className="chip border-border bg-panel-2 text-fg-muted">{r.type.replace('-', ' ')}</span></td>
                <td className="td text-right text-[12px] text-fg-subtle tabnum whitespace-nowrap">{fmtDateTime(r.ts)}</td>
                <td className="td text-fg-muted tabnum">{r.sizeKb} KB</td>
                <td className="td text-right">
                  <button className="btn btn-xs btn-secondary" onClick={async () => {
                    const md = await fetchReport(r.type)
                    const saved = await exportText(`${r.id}.md`, md, 'text/markdown')
                    if (saved) toast(`Saved to ${saved}`)
                  }}>
                    <History size={12} /> Fetch
                  </button>
                </td>
              </tr>
            ))}
            {items.length === 0 && <tr><td colSpan={5} className="td text-[12px] text-fg-subtle">Generate a report to see it listed here.</td></tr>}
          </tbody>
        </table>
      </div>

      <p className="text-[11px] text-fg-subtle flex items-center gap-1.5">
        <Download size={14} /> Reports query the live database - every generation event is audit-logged with your identity.
      </p>
    </div>
  )
}

/** Minimal, dependency-free Markdown renderer for generated reports (headings, lists, tables, code, emphasis). */
function MarkdownView({ md }: { md: string }) {
  const lines = md.split(/\r?\n/)
  const blocks: ReactNode[] = []
  let i = 0
  let key = 0

  const inline = (text: string): ReactNode[] => {
    const parts = text.split(/(\*\*[^*]+\*\*|`[^`]+`)/g)
    return parts.filter(Boolean).map((p, idx) => {
      if (p.startsWith('**') && p.endsWith('**')) return <strong key={idx} className="font-semibold">{p.slice(2, -2)}</strong>
      if (p.startsWith('`') && p.endsWith('`')) return <code key={idx} className="id-mono rounded px-1 py-px" style={{ background: 'var(--panel-2)', border: '1px solid var(--border)' }}>{p.slice(1, -1)}</code>
      return <span key={idx}>{p}</span>
    })
  }

  while (i < lines.length) {
    const line = lines[i]

    if (line.startsWith('```')) {
      const buf: string[] = []
      i += 1
      while (i < lines.length && !lines[i].startsWith('```')) { buf.push(lines[i]); i += 1 }
      i += 1
      blocks.push(<pre key={key++} className="id-mono text-[12px] leading-5 rounded-md p-3 overflow-x-auto whitespace-pre-wrap break-all" style={{ background: 'var(--panel-2)', border: '1px solid var(--border)' }}>{buf.join('\n')}</pre>)
      continue
    }

    if (line.startsWith('|') && i + 1 < lines.length && /^\|[\s:|-]+\|?\s*$/.test(lines[i + 1] ?? '')) {
      const header = line.split('|').slice(1, -1).map((c) => c.trim())
      i += 2
      const rows: string[][] = []
      while (i < lines.length && lines[i].startsWith('|')) {
        rows.push(lines[i].split('|').slice(1, -1).map((c) => c.trim()))
        i += 1
      }
      blocks.push(
        <div key={key++} className="overflow-x-auto">
          <table className="w-full">
            <thead><tr className="border-b border-border">{header.map((h, hi) => <th key={hi} className="th">{inline(h)}</th>)}</tr></thead>
            <tbody>
              {rows.map((r, ri) => (
                <tr key={ri} className="border-b border-border/50 last:border-0">
                  {r.map((c, ci) => <td key={ci} className="td">{inline(c)}</td>)}
                </tr>
              ))}
            </tbody>
          </table>
        </div>,
      )
      continue
    }

    const heading = /^(#{1,4})\s+(.*)$/.exec(line)
    if (heading) {
      const level = heading[1].length
      const text = heading[2]
      if (level === 1) blocks.push(<h3 key={key++} className="text-[18px] font-semibold tracking-tight mt-5 mb-2 first:mt-0">{inline(text)}</h3>)
      else if (level === 2) blocks.push(<h4 key={key++} className="text-[15px] font-semibold mt-4 mb-1.5">{inline(text)}</h4>)
      else blocks.push(<h5 key={key++} className="text-[13px] font-semibold mt-3 mb-1">{inline(text)}</h5>)
      i += 1
      continue
    }

    if (/^[-*]\s+/.test(line)) {
      const items: string[] = []
      while (i < lines.length && /^[-*]\s+/.test(lines[i])) { items.push(lines[i].replace(/^[-*]\s+/, '')); i += 1 }
      blocks.push(
        <ul key={key++} className="list-disc pl-5 space-y-1 my-2">
          {items.map((it, idx) => <li key={idx}>{inline(it)}</li>)}
        </ul>,
      )
      continue
    }

    if (/^\d+\.\s+/.test(line)) {
      const items: string[] = []
      while (i < lines.length && /^\d+\.\s+/.test(lines[i])) { items.push(lines[i].replace(/^\d+\.\s+/, '')); i += 1 }
      blocks.push(
        <ol key={key++} className="list-decimal pl-5 space-y-1 my-2">
          {items.map((it, idx) => <li key={idx}>{inline(it)}</li>)}
        </ol>,
      )
      continue
    }

    if (line.trim() === '') { i += 1; continue }

    const buf: string[] = []
    while (i < lines.length && lines[i].trim() !== '' && !/^(#{1,4}\s|[-*]\s|\d+\.\s|\||```)/.test(lines[i])) { buf.push(lines[i]); i += 1 }
    blocks.push(<p key={key++} className="my-2 text-fg-muted">{inline(buf.join(' '))}</p>)
  }

  return <div>{blocks}</div>
}
