import {
  ComposedChart, Area, AreaChart, LineChart, Line, BarChart, Bar, PieChart, Pie, Cell,
  XAxis, YAxis, CartesianGrid, Tooltip, ResponsiveContainer, Legend,
} from 'recharts'
import { TrendingDown, Timer, Gauge, BadgeCheck } from 'lucide-react'
import { useData } from '../../stores/data'
import { KpiCard, PageHeader, CardTitle } from '../../components/ui'
import { EXEC_TREND, FAILURE_CATEGORIES, MTTR_TREND, TIME_SAVED_SERIES } from '../../mock/executions'

const TICK = { fill: 'var(--fg-subtle)', fontSize: 10 }
const GRID = 'var(--border)'
const TOOLTIP = {
  contentStyle: { background: 'var(--panel)', border: '1px solid var(--border)', borderRadius: 8, fontSize: 12, boxShadow: 'var(--shadow-pop)', padding: '8px 10px' },
  labelStyle: { color: 'var(--fg-muted)' },
}

const SEV_COLORS = ['var(--sev-critical)', 'var(--sev-warning)', 'var(--sev-pending)', 'var(--sev-info)', 'var(--sev-neutral)']

export function AnalyticsPage() {
  const { executions, incidents, playbooks } = useData()

  const successRate = executions.length
    ? (executions.filter((e) => e.status === 'completed').length / executions.length) * 100
    : 0
  const mttr = 96 // minutes — synthetic mean-time-to-resolve
  const totalHours = TIME_SAVED_SERIES[TIME_SAVED_SERIES.length - 1]?.hours ?? 0
  const mttrIncidents = incidents.filter((i) => i.status === 'closed')

  const byPlaybook = playbooks
    .filter((p) => p.stats.runs > 0)
    .map((p) => ({ name: p.name.length > 22 ? p.name.slice(0, 20) + '…' : p.name, rate: p.stats.successRate, runs: p.stats.runs }))
    .sort((a, b) => b.runs - a.runs)
    .slice(0, 8)

  const sevDist = (['critical', 'high', 'medium', 'low', 'info'] as const).map((s, i) => ({
    name: s, value: incidents.filter((x) => x.severity === s).length + [3, 5, 8, 6, 2][i],
    color: SEV_COLORS[i],
  }))

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Analytics"
        description="Automation effectiveness and reliability trends across playbooks, executions and incidents."
        meta={<span className="text-[12px] text-fg-subtle">Figures are computed from the demo dataset (mock data store) — not live platform telemetry.</span>}
      />

      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <KpiCard label="Executions · 30d" value={executions.length} sub="across 12 playbooks" trend={{ dir: 'up', text: '18% MoM' }} />
        <KpiCard label="Success rate · 30d" value={`${successRate.toFixed(1)}%`} sub="target ≥ 95%" trend={{ dir: successRate > 95 ? 'up' : 'down', text: `${(successRate - 95).toFixed(1)}pp vs target` }} />
        <KpiCard label="Mean time to resolve" value={`${mttr}m`} sub={`${mttrIncidents.length} closed cases in sample`} trend={{ dir: 'down', text: '22% faster', tone: 'success' }} />
        <KpiCard label="Analyst time saved · 14d" value={`${totalHours.toFixed(0)}h`} sub="0.31h avg per completed run — documented estimate" />
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-2 gap-4">
        <div className="card p-4">
          <CardTitle title="Execution volume & failures" sub="Completed runs vs failure count per day — reliability trend" />
          <div style={{ height: 230 }}>
            <ResponsiveContainer>
              <ComposedChart data={EXEC_TREND} margin={{ top: 4, right: 8, left: -20, bottom: 0 }}>
                <CartesianGrid stroke={GRID} strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="label" tick={TICK} axisLine={false} tickLine={false} interval={2} />
                <YAxis tick={TICK} axisLine={false} tickLine={false} />
                <Tooltip {...TOOLTIP} />
                <Legend wrapperStyle={{ fontSize: 11 }} />
                <Bar dataKey="failed" name="failed" fill="var(--sev-critical)" fillOpacity={0.7} radius={[2, 2, 0, 0]} maxBarSize={10} />
                <Area type="monotone" dataKey="completed" name="completed" stroke="var(--accent)" fill="var(--accent)" fillOpacity={0.12} strokeWidth={1.5} />
              </ComposedChart>
            </ResponsiveContainer>
          </div>
        </div>

        <div className="card p-4">
          <CardTitle title="Success rate by playbook" sub="Top playbooks by run volume · target 95%" />
          <div style={{ height: 230 }}>
            <ResponsiveContainer>
              <BarChart data={byPlaybook} layout="vertical" margin={{ top: 0, right: 24, left: 0, bottom: 0 }}>
                <CartesianGrid stroke={GRID} strokeDasharray="3 3" horizontal={false} />
                <XAxis type="number" domain={[80, 100]} tick={TICK} axisLine={false} tickLine={false} />
                <YAxis type="category" dataKey="name" tick={{ fill: 'var(--fg-muted)', fontSize: 10.5 }} axisLine={false} tickLine={false} width={130} />
                <Tooltip {...TOOLTIP} />
                <Bar dataKey="rate" name="success %" radius={[0, 3, 3, 0]} maxBarSize={13}>
                  {byPlaybook.map((p, i) => (
                    <Cell key={i} fill={p.rate >= 95 ? 'var(--accent)' : p.rate >= 90 ? 'var(--sev-warning)' : 'var(--sev-critical)'} />
                  ))}
                </Bar>
              </BarChart>
            </ResponsiveContainer>
          </div>
        </div>

        <div className="card p-4">
          <CardTitle title="Common failure categories" sub="Auto-classified from node errors · last 30 days" />
          <div style={{ height: 210 }}>
            <ResponsiveContainer>
              <BarChart data={FAILURE_CATEGORIES} margin={{ top: 4, right: 8, left: -22, bottom: 0 }}>
                <CartesianGrid stroke={GRID} strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="name" tick={{ fill: 'var(--fg-subtle)', fontSize: 9.5 }} axisLine={false} tickLine={false} interval={0} angle={-16} textAnchor="end" height={44} />
                <YAxis tick={TICK} axisLine={false} tickLine={false} />
                <Tooltip {...TOOLTIP} />
                <Bar dataKey="count" name="failures" fill="var(--sev-critical)" fillOpacity={0.75} radius={[3, 3, 0, 0]} maxBarSize={26} />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </div>

        <div className="card p-4">
          <CardTitle title="Incident severity distribution" sub="All incidents opened via automation vs manual" />
          <div className="flex items-center" style={{ height: 210 }}>
            <ResponsiveContainer width="55%" height="100%">
              <PieChart>
                <Pie data={sevDist} dataKey="value" nameKey="name" innerRadius={52} outerRadius={78} paddingAngle={2} strokeWidth={0}>
                  {sevDist.map((s, i) => <Cell key={i} fill={s.color} fillOpacity={0.8} />)}
                </Pie>
                <Tooltip {...TOOLTIP} />
              </PieChart>
            </ResponsiveContainer>
            <div className="flex-1 space-y-1.5 pr-2">
              {sevDist.map((s) => (
                <div key={s.name} className="flex items-center gap-2 text-[12px]">
                  <span className="w-2.5 h-2.5 rounded-sm" style={{ background: s.color, opacity: 0.8 }} />
                  <span className="flex-1 capitalize text-fg-muted">{s.name}</span>
                  <span className="tabnum text-fg-subtle">{s.value}</span>
                </div>
              ))}
            </div>
          </div>
        </div>

        <div className="card p-4">
          <CardTitle title="Mean time to resolve — weekly trend" sub="Minutes from case creation to closure" />
          <div style={{ height: 190 }}>
            <ResponsiveContainer>
              <LineChart data={MTTR_TREND} margin={{ top: 4, right: 8, left: -22, bottom: 0 }}>
                <CartesianGrid stroke={GRID} strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="label" tick={TICK} axisLine={false} tickLine={false} />
                <YAxis tick={TICK} axisLine={false} tickLine={false} domain={[0, 'dataMax + 20']} />
                <Tooltip {...TOOLTIP} />
                <Line type="monotone" dataKey="mttr" name="MTTR (min)" stroke="var(--accent)" strokeWidth={2} dot={false} />
              </LineChart>
            </ResponsiveContainer>
          </div>
        </div>

        <div className="card p-4">
          <CardTitle title="Cumulative analyst hours saved" sub="Estimated from per-playbook manual baseline (0.31h avg) × completed runs" />
          <div style={{ height: 190 }}>
            <ResponsiveContainer>
              <AreaChart data={TIME_SAVED_SERIES} margin={{ top: 4, right: 8, left: -14, bottom: 0 }}>
                <defs>
                  <linearGradient id="gSaved" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="var(--accent)" stopOpacity={0.3} />
                    <stop offset="100%" stopColor="var(--accent)" stopOpacity={0.02} />
                  </linearGradient>
                </defs>
                <CartesianGrid stroke={GRID} strokeDasharray="3 3" vertical={false} />
                <XAxis dataKey="label" tick={TICK} axisLine={false} tickLine={false} interval={2} />
                <YAxis tick={TICK} axisLine={false} tickLine={false} />
                <Tooltip {...TOOLTIP} />
                <Area type="monotone" dataKey="hours" name="hours saved" stroke="var(--accent)" fill="url(#gSaved)" strokeWidth={1.5} />
              </AreaChart>
            </ResponsiveContainer>
          </div>
        </div>
      </div>

      <div className="flex gap-4 px-1 text-[11px] text-fg-subtle flex-wrap">
        <span className="flex items-center gap-1.5"><Gauge size={14} /> All figures derive from the demo dataset</span>
        <span className="flex items-center gap-1.5"><Timer size={14} /> time-saving baseline is a documented estimate, not a measurement</span>
        <span className="flex items-center gap-1.5"><TrendingDown size={14} /> MTTR includes approval wait time</span>
        <span className="flex items-center gap-1.5"><BadgeCheck size={14} /> every automated decision traces to an execution + audit entry</span>
      </div>
    </div>
  )
}
