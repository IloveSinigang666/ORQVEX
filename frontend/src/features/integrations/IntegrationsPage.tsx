import { useState, type CSSProperties } from 'react'
import { useMutation, useQueryClient, useQuery } from '@tanstack/react-query'
import { RefreshCw, CircleCheck, CircleAlert, CircleX, Settings2, Terminal } from 'lucide-react'
import { useUi } from '../../stores/ui'
import { useIntegrations } from '../../api/hooks'
import { testIntegration, updateIntegration, fetchIntegrationUsage, fetchCredentials } from '../../api/endpoints'
import { Toggle, Modal, Field, Progress, Dot, PageHeader, toneBg, useNow } from '../../components/ui'
import { fmtRel, fmtDateTime, cn } from '../../lib/utils'
import type { IntegrationRow } from '../../api/endpoints'

const CAT_LABELS: Record<string, string> = {
  siem: 'SIEM', edr: 'EDR', tip: 'Threat intelligence', notify: 'Notifications', ticketing: 'Ticketing',
}

type Tone = 'success' | 'pending' | 'critical' | 'info' | 'neutral'

const TONE_CHIP: Record<Tone, CSSProperties> = {
  success: { background: 'var(--sev-success-bg)', color: 'var(--sev-success-fg)', border: '1px solid var(--sev-success-border)' },
  pending: { background: 'var(--sev-pending-bg)', color: 'var(--sev-pending-fg)', border: '1px solid var(--sev-pending-border)' },
  critical: { background: 'var(--sev-critical-bg)', color: 'var(--sev-critical-fg)', border: '1px solid var(--sev-critical-border)' },
  info: { background: 'var(--sev-info-bg)', color: 'var(--sev-info-fg)', border: '1px solid var(--sev-info-border)' },
  neutral: { background: 'var(--sev-neutral-bg)', color: 'var(--sev-neutral-fg)', border: '1px solid var(--sev-neutral-border)' },
}

const HEALTH_TONE: Record<string, Tone> = {
  healthy: 'success', degraded: 'pending', error: 'critical',
}

const HEALTH_ICON_STYLE: Record<string, CSSProperties> = {
  healthy: { borderColor: 'var(--sev-success-border)', background: 'var(--sev-success-bg)', color: 'var(--sev-success-fg)' },
  degraded: { borderColor: 'var(--sev-pending-border)', background: 'var(--sev-pending-bg)', color: 'var(--sev-pending-fg)' },
  error: { borderColor: 'var(--sev-critical-border)', background: 'var(--sev-critical-bg)', color: 'var(--sev-critical-fg)' },
}

export function IntegrationsPage() {
  const { toast } = useUi()
  const queryClient = useQueryClient()
  const { data, isLoading } = useIntegrations(true)
  const [configuring, setConfiguring] = useState<IntegrationRow | null>(null)
  const [testing, setTesting] = useState<string | null>(null)
  const [usageFor, setUsageFor] = useState<IntegrationRow | null>(null)
  useNow(10_000)

  const items = data?.items ?? []
  const counts = {
    healthy: items.filter((i) => i.healthStatus === 'healthy' && i.enabled).length,
    degraded: items.filter((i) => i.healthStatus === 'degraded').length,
    error: items.filter((i) => i.healthStatus === 'error').length,
    disabled: items.filter((i) => !i.enabled).length,
  }

  const testMut = useMutation({
    mutationFn: (key: string) => testIntegration(key),
    onSuccess: (res, key) => {
      res.status === 'healthy'
        ? toast(`${key} health check passed (${res.latencyMs}ms)`)
        : toast(`${key} health: ${res.status}`, 'error')
      void queryClient.invalidateQueries({ queryKey: ['integrations'] })
    },
  })

  const modeMut = useMutation({
    mutationFn: (p: { key: string; mode: string; enabled?: boolean }) =>
      updateIntegration(p.key, { mode: p.mode, enabled: p.enabled }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['integrations'] }),
  })

  const credQuery = useQuery({
    queryKey: ['credentials'],
    queryFn: fetchCredentials,
    enabled: !!configuring,
  })

  const grouped = Object.entries(CAT_LABELS).map(([cat, label]) => ({
    cat, label, items: items.filter((i) => i.category === cat),
  })).filter((g) => g.items.length > 0)

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Integrations"
        description="Live connector framework - rate limits, cache and circuit breakers per integration."
        meta={
          <div className="flex flex-wrap items-center gap-2">
            <span className="chip" style={TONE_CHIP.success}><CircleCheck size={12} /> {counts.healthy} healthy</span>
            <span className="chip" style={TONE_CHIP.pending}><CircleAlert size={12} /> {counts.degraded} degraded</span>
            <span className="chip" style={TONE_CHIP.critical}><CircleX size={12} /> {counts.error} failing</span>
            <span className="chip border-border bg-panel-2 text-fg-muted">{counts.disabled} disabled</span>
          </div>
        }
      />

      {isLoading && <div className="text-[12px] text-fg-subtle">Loading integrations...</div>}

      {grouped.map((g) => (
        <section key={g.cat}>
          <h2 className="text-[12px] font-semibold uppercase tracking-wider text-fg-subtle mb-2">{g.label}</h2>
          <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
            {g.items.map((i) => {
              const Icon = i.healthStatus === 'healthy' ? CircleCheck : i.healthStatus === 'degraded' ? CircleAlert : CircleX
              const tone = HEALTH_TONE[i.healthStatus] ?? 'neutral'
              return (
                <div key={i.key} className={cn('card p-3.5', !i.enabled && 'opacity-75')}>
                  <div className="flex items-start gap-2.5 mb-2">
                    <span className="flex items-center justify-center w-8 h-8 rounded-md border shrink-0"
                      style={HEALTH_ICON_STYLE[i.healthStatus] ?? { borderColor: 'var(--border)', background: 'var(--panel-2)', color: 'var(--fg-subtle)' }}>
                      <Icon size={15} />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <h3 className="text-[13px] font-semibold truncate">{i.name}</h3>
                        {i.mode === 'fixture' && <span className="chip border-border bg-panel-2 text-fg-muted text-[9.5px]">FIXTURE DATA</span>}
                      </div>
                      <p className="text-[11px] text-fg-subtle leading-4 mt-0.5">
                        {i.enabled ? `${i.callsToday} calls today · ${i.cachedCalls} cached · ${i.errorsToday} errors` : 'disabled'}
                      </p>
                    </div>
                    <Toggle checked={i.enabled} onChange={(v) => modeMut.mutate({ key: i.key, mode: i.mode, enabled: v })} />
                  </div>

                  <div className="flex items-center gap-3 text-[11px] text-fg-subtle mb-2">
                    <span className="flex items-center gap-1.5"><Dot color={toneBg(tone)} />{i.healthStatus}</span>
                    <span className="tabnum">{i.healthLatencyMs ? `${i.healthLatencyMs}ms` : '-'}</span>
                    <span className="tabnum">rate {i.rateLimitPerMin}/min</span>
                    <span className="id-mono">auth: {i.hasCredential ? 'vault' : i.mode}</span>
                  </div>

                  <div className="mb-2.5">
                    <div className="flex justify-between text-[10px] text-fg-subtle mb-0.5">
                      <span>error budget (last 24h)</span>
                      <span className="tabnum">{i.callsToday ? Math.round((i.errorsToday / Math.max(i.callsToday, 1)) * 100) : 0}%</span>
                    </div>
                    <Progress value={i.callsToday ? (i.errorsToday / Math.max(i.callsToday, 1)) * 100 : 0} className="h-1"
                      color={i.errorsToday === 0 ? 'var(--sev-success)' : i.errorsToday < 5 ? 'var(--sev-warning)' : 'var(--sev-critical)'} />
                  </div>

                  <div className="flex items-center gap-1.5">
                    <button className="btn btn-xs btn-secondary" disabled={!i.enabled || testing === i.key || testMut.isPending}
                      onClick={async () => { setTesting(i.key); try { await testMut.mutateAsync(i.key) } finally { setTesting(null) } }}>
                      <RefreshCw size={12} className={testing === i.key ? 'animate-spin' : ''} /> Test
                    </button>
                    <button className="btn btn-xs btn-secondary" onClick={() => setConfiguring(i)}><Settings2 size={12} /> Configure</button>
                    <button className="btn btn-xs btn-ghost" onClick={() => setUsageFor(i)}><Terminal size={12} /> Calls</button>
                    <span className="ml-auto text-[10px] text-fg-subtle tabnum">{i.lastHealthAt ? `checked ${fmtRel(i.lastHealthAt)}` : 'never checked'}</span>
                  </div>
                </div>
              )
            })}
          </div>
        </section>
      ))}

      {/* Configure modal */}
      <Modal open={!!configuring} onClose={() => setConfiguring(null)} title={`Configure - ${configuring?.name ?? ''}`} width={520}>
        {configuring && (
          <form onSubmit={(e) => {
            e.preventDefault()
            const fd = new FormData(e.target as HTMLFormElement)
            const mode = fd.get('mode') as string
            const baseUrl = ((fd.get('baseUrl') as string) || '').trim()
            const credentialId = fd.get('credentialId') as string
            updateIntegration(configuring.key, {
              mode,
              baseUrl,
              ...(credentialId ? { credentialId } : {}),
            }).then(() => {
              toast(`${configuring.name} configuration saved - reloaded`)
              void queryClient.invalidateQueries({ queryKey: ['integrations'] })
              setConfiguring(null)
            }).catch(() => toast('Failed to save configuration', 'error'))
          }}>
            <Field label="Mode" hint="Fixture returns deterministic data (safe for demos/tests). Live calls the real API and requires a vault credential.">
              <select name="mode" className="input" defaultValue={configuring.mode}>
                <option value="fixture">fixture (deterministic, no external calls)</option>
                <option value="live">live (real API, credential required)</option>
              </select>
            </Field>
            <Field label="Base URL" hint="Environment-specific endpoint of the upstream system - e.g. where the Aegis EDR console's API listens. Required for live mode.">
              <input name="baseUrl" className="input id-mono" defaultValue={configuring.baseUrl ?? ''} placeholder="http://host:port" />
            </Field>
            <Field label="Credential" hint={configuring.hasCredential ? 'A vault credential is linked to this integration. Select none to unlink.' : 'Link a credential stored in the Credential Vault. Live mode without one reports degraded.'}>
              <select name="credentialId" className="input" defaultValue={configuring.credentialId ?? ''}>
                <option value="">none (unlink)</option>
                {(credQuery.data?.items ?? []).map((c) => (
                  <option key={c.id} value={c.id}>{c.name} ({c.type}, {c.masked})</option>
                ))}
              </select>
            </Field>
            <div className="grid grid-cols-2 gap-3">
              <Field label="Rate limit (req/min)"><input type="number" className="input" disabled defaultValue={configuring.rateLimitPerMin} /></Field>
              <Field label="Timeout (ms)"><input type="number" className="input" disabled defaultValue={configuring.timeoutMs} /></Field>
            </div>
            <div className="rounded-md border border-border bg-panel-2 p-3 text-[11px] text-fg-muted leading-4">
              Egress control: only this integration's allowlisted domains are reachable; SSRF guards block private ranges; payloads carry the minimum necessary fields.
            </div>
            <div className="flex justify-end gap-2 mt-3">
              <button type="button" className="btn btn-secondary" onClick={() => setConfiguring(null)}>Cancel</button>
              <button type="submit" className="btn btn-primary">Save configuration</button>
            </div>
          </form>
        )}
      </Modal>

      {/* Usage modal */}
      <UsageModal integration={usageFor} onClose={() => setUsageFor(null)} />
    </div>
  )
}

function UsageModal({ integration, onClose }: { integration: IntegrationRow | null; onClose: () => void }) {
  const [rows, setRows] = useState<Array<{ action: string; status: string; latencyMs: number; params: string; ts: number }>>([])
  useState(() => {
    if (integration) {
      fetchIntegrationUsage(integration.key).then((r) => setRows(r.items)).catch(() => setRows([]))
    }
    return null
  })
  return (
    <Modal open={!!integration} onClose={onClose} title={`Recent calls - ${integration?.name ?? ''}`} width={640}>
      <table className="w-full">
        <thead><tr className="border-b border-border">
          <th className="th">Action</th><th className="th">Status</th><th className="th">Latency</th><th className="th">Params (redacted)</th><th className="th">When</th>
        </tr></thead>
        <tbody>
          {rows.map((c, i) => (
            <tr key={i} className="border-b border-border/50 last:border-0">
              <td className="td id-mono">{c.action}</td>
              <td className="td"><span className="chip" style={TONE_CHIP[c.status === 'ok' ? 'success' : c.status === 'cached' ? 'info' : 'critical']}>{c.status}</span></td>
              <td className="td tabnum text-fg-muted">{c.latencyMs}ms</td>
              <td className="td id-mono text-[11px] text-fg-muted max-w-[240px] truncate">{c.params}</td>
              <td className="td text-right text-[12px] text-fg-subtle tabnum whitespace-nowrap">{fmtDateTime(c.ts)}</td>
            </tr>
          ))}
          {rows.length === 0 && <tr><td colSpan={5} className="td text-[12px] text-fg-subtle">No calls logged yet.</td></tr>}
        </tbody>
      </table>
    </Modal>
  )
}
