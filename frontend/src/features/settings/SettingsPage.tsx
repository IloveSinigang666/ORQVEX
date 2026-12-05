import { useState, type CSSProperties } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Plus, Save, Copy, RefreshCw, Webhook, ShieldCheck, CircleX, LoaderCircle, Trash2, Send, HardDrive } from 'lucide-react'
import { useUi } from '../../stores/ui'
import { USERS, PERMISSIONS, ROLE_MATRIX, SCHEDULED_JOBS } from '../../mock/data'
import { useAudit, useAuditVerify, useServiceStatus } from '../../api/hooks'
import { isDesktop } from '../../api/transport'
import { resetData, fetchChannels, createChannel, deleteChannel, setChannelEnabled, testChannel, fetchWebhookSources, rotateWebhookSource } from '../../api/endpoints'
import { DataTable, type Column } from '../../components/DataTable'
import { Avatar, Toggle, Modal, Field, PageHeader, CardTitle, Skeleton, ConfirmDialog } from '../../components/ui'
import { fmtDateTime, fmtRel, cn } from '../../lib/utils'
import type { AppUser } from '../../mock/types'
import type { AuditRow } from '../../api/endpoints'

// Multi-tenant sections (users/roles) exist on the web build only - the
// desktop is single-machine. The Service section is desktop-only.
const WEB_SECTIONS = [
  { id: 'users', label: 'Users' },
  { id: 'roles', label: 'Roles & permissions' },
  { id: 'audit', label: 'Audit log' },
  { id: 'notifications', label: 'Notifications' },
  { id: 'retention', label: 'Data retention' },
  { id: 'workers', label: 'Workers & scheduler' },
  { id: 'api', label: 'API & webhooks' },
  { id: 'danger', label: 'Danger zone' },
]
const DESKTOP_SECTIONS = [
  { id: 'service', label: 'Service' },
  { id: 'audit', label: 'Audit log' },
  { id: 'notifications', label: 'Notifications' },
  { id: 'ingest', label: 'Ingest & webhooks' },
  { id: 'danger', label: 'Danger zone' },
]

type Tone = 'success' | 'critical' | 'neutral'

const TONE_CHIP: Record<Tone, CSSProperties> = {
  success: { background: 'var(--sev-success-bg)', color: 'var(--sev-success-fg)', border: '1px solid var(--sev-success-border)' },
  critical: { background: 'var(--sev-critical-bg)', color: 'var(--sev-critical-fg)', border: '1px solid var(--sev-critical-border)' },
  neutral: { background: 'var(--sev-neutral-bg)', color: 'var(--sev-neutral-fg)', border: '1px solid var(--sev-neutral-border)' },
}

export function SettingsPage() {
  const { toast, session } = useUi()
  const queryClient = useQueryClient()
  const desktop = isDesktop()
  const sections = desktop ? DESKTOP_SECTIONS : WEB_SECTIONS
  const [section, setSection] = useState(desktop ? 'service' : 'users')
  const [inviteOpen, setInviteOpen] = useState(false)
  const [resetOpen, setResetOpen] = useState(false)

  const resetMut = useMutation({
    mutationFn: resetData,
    onSuccess: (res) => {
      toast(`Activity data cleared (${res.rowsCleared} rows) - demo dataset re-seeded (${res.alertsNow} alerts)`)
      void queryClient.invalidateQueries()
      setResetOpen(false)
    },
    onError: () => toast('Reset failed - check the server log', 'error'),
  })

  const userCols: Column<AppUser>[] = [
    { key: 'name', header: 'User', sort: (a, b) => a.name.localeCompare(b.name),
      render: (u) => (
        <div className="flex items-center gap-2.5">
          <Avatar name={u.name} size={26} />
          <div>
            <div className="text-[13px] font-medium">{u.name}</div>
            <div className="text-[11px] text-fg-subtle">{u.email}</div>
          </div>
        </div>
      ) },
    { key: 'role', header: 'Role', width: '110px',
      render: (u) => <span className="chip capitalize" style={{ background: 'var(--accent-soft)', color: 'var(--accent)', border: '1px solid color-mix(in srgb, var(--accent) 30%, transparent)' }}>{u.role}</span> },
    { key: 'active', header: 'Active', width: '80px', render: (u) => <Toggle checked={u.active} /> },
    { key: 'lastActive', header: 'Last active', width: '110px', className: 'text-right',
      render: (u) => <span className="text-[12px] text-fg-subtle tabnum whitespace-nowrap">{fmtRel(u.lastActive)}</span> },
  ]

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Settings"
        description="Workspace configuration - users, roles, audit chain, notifications, retention, workers and API surface."
      />

      <div className="flex items-start gap-5">
        {/* Section nav */}
        <nav className="w-48 shrink-0 py-1" aria-label="Settings sections">
          {sections.map((s) => (
            <button key={s.id} onClick={() => setSection(s.id)} aria-pressed={section === s.id}
              className={cn('block w-full text-left px-2.5 py-1.5 rounded-md text-[13px] font-medium mb-0.5 cursor-pointer transition-colors',
                section === s.id ? 'bg-accent-soft text-accent' : 'text-fg-muted hover:text-fg hover:bg-panel-2')}>
              {s.label}
            </button>
          ))}
        </nav>

        <div className="flex-1 min-w-0 space-y-4">
          {section === 'users' && (
            <div className="card p-4">
              <CardTitle title="Users" sub="Authentication via SSO with MFA in production; local accounts for break-glass only."
                right={<button className="btn btn-primary" onClick={() => setInviteOpen(true)}><Plus size={14} /> Invite user</button>} />
              <DataTable columns={userCols} rows={USERS} />
            </div>
          )}

          {section === 'roles' && (
            <div className="card p-4">
              <CardTitle title="Roles & permissions" sub="RBAC matrix - enforced on every API route. Admin is immutable." />
              <div className="overflow-x-auto">
                <table className="w-full">
                  <thead><tr className="border-b border-border">
                    <th className="th">Permission</th>
                    {Object.keys(ROLE_MATRIX).map((r) => <th key={r} className="th capitalize text-center">{r}</th>)}
                  </tr></thead>
                  <tbody>
                    {PERMISSIONS.map((p) => (
                      <tr key={p} className="border-b border-border/50 last:border-0">
                        <td className="td id-mono text-fg-muted">{p}</td>
                        {Object.keys(ROLE_MATRIX).map((r) => (
                          <td key={r} className="td text-center">
                            {ROLE_MATRIX[r][p]
                              ? <Check size={14} className="inline" style={{ color: r === 'admin' ? 'var(--accent)' : 'var(--sev-success)' }} />
                              : <span className="text-fg-subtle/50">-</span>}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {section === 'audit' && <AuditSection />}

          {section === 'notifications' && (
            <div className="space-y-3">
              {session?.role === 'admin' && <ChannelsCard />}
              <div className="card p-4">
                <CardTitle title="Notification preferences" />
              <div className="divide-y divide-border">
                {[
                  ['Approval requests', 'Notify me when a playbook pauses for my decision', true],
                  ['Execution failures', 'Notify on failed or timed-out executions of my playbooks', true],
                  ['Incident assignments', 'Notify when a case is assigned to me', true],
                  ['Escalations', 'Escalate unacknowledged approvals to admin after TTL', true],
                  ['Digest', 'Daily digest of automation metrics at 08:00 UTC', false],
                ].map(([title, desc, on]) => (
                  <div key={title as string} className="flex items-center gap-4 py-3">
                    <div className="flex-1">
                      <div className="text-[13px] font-medium">{title}</div>
                      <div className="text-[11.5px] text-fg-subtle">{desc}</div>
                    </div>
                    <Toggle checked={on as boolean} onChange={() => toast('Preference saved (mockup)', 'info')} />
                  </div>
                ))}
              </div>
            </div>
              </div>
          )}

          {section === 'retention' && (
            <div className="space-y-3">
              <div className="card p-4">
                <CardTitle title="Data retention" sub="Cleanup job runs nightly. Audit logs are append-only and exempt from deletion - they rotate to cold storage." />
                <div className="divide-y divide-border">
                  {[['Raw events', 30], ['Alerts', 90], ['Executions & node logs', 90], ['Notifications', 30], ['Reports', 90], ['Audit logs', 365]].map(([label, days]) => (
                    <div key={label as string} className="flex items-center gap-4 py-3">
                      <div className="text-[13px] flex-1">{label}</div>
                      <input type="number" className="input w-24 tabnum" defaultValue={days as number} min={1} />
                      <span className="text-[12px] text-fg-subtle w-10">days</span>
                    </div>
                  ))}
                </div>
              </div>
              <button className="btn btn-primary" onClick={() => toast('Retention policy saved - next cleanup run applies it', 'info')}><Save size={14} /> Save policy</button>
            </div>
          )}

          {section === 'workers' && (
            <div className="space-y-4">
              <div className="card p-4">
                <CardTitle title="Workers & scheduler" sub="Execution workers consume the Redis Streams queue with lease-based recovery." />
                <div className="divide-y divide-border">
                  {[['Worker concurrency', 8, 'parallel node executions per worker'], ['Node timeout', 30, 'seconds before a node is marked timed_out'], ['Retry attempts', 3, 'with exponential backoff + jitter'], ['Duplicate suppression window', 15, 'minutes for dedup keys'], ['Recovery lease TTL', 60, 'seconds before orphaned executions are requeued']].map(([label, val, desc]) => (
                    <div key={label as string} className="flex items-center gap-4 py-3">
                      <div className="flex-1">
                        <div className="text-[13px] font-medium">{label}</div>
                        <div className="text-[11px] text-fg-subtle">{desc}</div>
                      </div>
                      <input type="number" className="input w-24 tabnum" defaultValue={val as number} min={1} />
                    </div>
                  ))}
                </div>
              </div>
              <div className="card p-4">
                <CardTitle title="Scheduled jobs" />
                <table className="w-full">
                  <thead><tr className="border-b border-border"><th className="th">Job</th><th className="th">Cron</th><th className="th">Playbook</th><th className="th">Last run</th><th className="th">Enabled</th></tr></thead>
                  <tbody>
                    {SCHEDULED_JOBS.map((j) => (
                      <tr key={j.id} className="border-b border-border/50 last:border-0">
                        <td className="td font-medium">{j.name}</td>
                        <td className="td id-mono text-fg-muted">{j.cron}</td>
                        <td className="td text-[12px] text-fg-muted">{j.playbook}</td>
                        <td className="td text-[12px] text-fg-muted tabnum whitespace-nowrap">{j.lastStatus} · {fmtRel(j.lastRun)}</td>
                        <td className="td"><Toggle checked={j.enabled} /></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          {section === 'service' && <ServiceSection />}

          {section === 'ingest' && <IngestSection />}

          {section === 'api' && (
            <div className="card p-4">
              <CardTitle title="API & webhooks" sub="Ingestion endpoints require HMAC-SHA256 signatures. Rotate the shared secret below - old signatures are honored for a 15-minute grace window." />
              <div className="space-y-3">
                <Field label="Alert ingestion endpoint">
                  <div className="flex gap-2">
                    <input className="input id-mono" readOnly value="POST https://soar.company.com/api/v1/ingest/webhook/{source}" onFocus={(e) => e.target.select()} />
                    <button className="btn btn-secondary shrink-0 btn-icon" aria-label="Copy endpoint URL" onClick={() => toast('Endpoint URL copied', 'info')}><Copy size={14} /></button>
                  </div>
                </Field>
                <Field label="Webhook signing secret" hint="Stored in the vault - displayed masked.">
                  <div className="flex gap-2">
                    <input className="input id-mono" readOnly value="whsec-••••••••••••5d33" />
                    <button className="btn btn-secondary shrink-0" onClick={() => toast('Secret rotated - update your SIEM webhook config', 'info')}><RefreshCw size={14} /> Rotate</button>
                  </div>
                </Field>
                <div className="rounded-md border border-border bg-panel-2 p-3 id-mono leading-5 text-fg-muted">
                  <div className="text-fg-subtle mb-1 flex items-center gap-1.5"><Webhook size={12} /> example signature header</div>
                  X-SOAR-Signature: t=1764489600,v1=8f3a…c21e
                </div>
              </div>
            </div>
          )}
        </div>
      </div>

      {section === 'danger' && session?.role === 'admin' && (
        <div className="card p-4" style={{ borderColor: 'var(--sev-critical-border)' }}>
          <CardTitle title="Danger zone" sub="Irreversible maintenance actions. Every action here is audit-logged." />
          <div className="flex items-center gap-4 py-2">
            <div className="flex-1">
              <div className="text-[13px] font-medium">Clear activity data</div>
              <div className="text-[11.5px] text-fg-subtle leading-4 mt-0.5">
                Deletes all alerts, incidents, executions, approvals, notifications, raw events and audit entries,
                then re-seeds the demo dataset. Users, roles, integrations (incl. the Aegis EDR link), vault
                credentials, webhook sources and playbooks are kept. All users are signed out.
              </div>
            </div>
            <button className="btn btn-danger shrink-0" onClick={() => setResetOpen(true)} disabled={resetMut.isPending}>
              <Trash2 size={14} /> Refresh data
            </button>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={resetOpen}
        onClose={() => setResetOpen(false)}
        onConfirm={() => resetMut.mutate()}
        title="Clear all activity data?"
        tone="danger"
        busy={resetMut.isPending}
        confirmLabel="Clear & re-seed"
        body={<>This permanently deletes every alert, incident, execution, approval, notification, raw event and
          audit entry. Users, integrations, vault credentials, webhook sources and playbooks are kept, and the demo
          dataset is re-created immediately. This cannot be undone.</>}
      />

      <Modal open={inviteOpen} onClose={() => setInviteOpen(false)} title="Invite user">
        <form onSubmit={(e) => { e.preventDefault(); toast('Invitation sent - SSO enrollment required on first login', 'info'); setInviteOpen(false) }}>
          <Field label="Email"><input className="input" type="email" placeholder="analyst@company.com" required /></Field>
          <Field label="Role">
            <select className="input"><option>analyst</option><option>approver</option><option>viewer</option><option>admin</option></select>
          </Field>
          <div className="flex justify-end gap-2"><button type="button" className="btn btn-secondary" onClick={() => setInviteOpen(false)}>Cancel</button>
            <button type="submit" className="btn btn-primary">Send invite</button></div>
        </form>
      </Modal>
    </div>
  )
}

// Desktop: live service identity, probed fresh (machine-verified values,
// never hand-typed). Includes the sample-data toggle: the preference lives
// in localStorage; flipping it clears (or re-creates) the demo dataset via
// the admin reset endpoint's includeDemo flag.
function ServiceSection() {
  const { toast } = useUi()
  const qc = useQueryClient()
  const { data: status, isLoading } = useServiceStatus()
  const s = status?.status

  // Desktop default: OFF - a native install starts clean.
  const [sampleData, setSampleData] = useState(() => localStorage.getItem('soar-sample-data') === 'on')
  const sampleMut = useMutation({
    mutationFn: (includeDemo: boolean) => resetData(includeDemo),
    onSuccess: (_res, includeDemo) => {
      localStorage.setItem('soar-sample-data', includeDemo ? 'on' : 'off')
      setSampleData(includeDemo)
      toast(includeDemo ? 'Sample data restored' : 'Sample data cleared - clean install state')
      void qc.invalidateQueries()
    },
    onError: () => toast('reset failed - check the service log', 'error'),
  })

  return (
    <div className="space-y-3">
      <div className="card p-4">
        <CardTitle title="Background service" sub="The SOAR service runs on this machine and owns the local database. The dashboard talks to it over a private named pipe - no network listener for the UI." />
        {isLoading || !s ? (
          <Skeleton className="h-24 w-full" />
        ) : (
          <div className="divide-y divide-border">
            {[
              ['Version', s.version ?? '-'],
              ['Process ID', String(s.pid ?? '-')],
              ['Started', s.startedAt ? fmtDateTime(Date.parse(s.startedAt)) : '-'],
              ['Pipe', s.pipeName ?? '-'],
              ['Ingest listener', s.ingestAddr ? `http://${s.ingestAddr} (loopback only)` : '-'],
            ].map(([label, value]) => (
              <div key={label} className="flex items-center gap-4 py-2.5">
                <div className="text-[12.5px] text-fg-muted w-40 shrink-0">{label}</div>
                <div className="text-[12.5px] id-mono truncate">{value}</div>
              </div>
            ))}
            <div className="flex items-center gap-4 py-2.5">
              <div className="text-[12.5px] text-fg-muted w-40 shrink-0 flex items-center gap-1.5"><HardDrive size={12} /> Data directory</div>
              <div className="text-[12px] id-mono truncate" title={s.dbPath}>{s.dbPath ?? '-'}</div>
            </div>
          </div>
        )}
      </div>

      <div className="card p-4">
        <CardTitle title="Sample data" sub="The first boot seeds a demo dataset (alerts, a case, playbooks) so the console is explorable immediately." />
        <div className="flex items-center gap-4 py-2">
          <div className="flex-1">
            <div className="text-[13px] font-medium">Include sample data</div>
            <div className="text-[11.5px] text-fg-subtle leading-4 mt-0.5">
              {sampleData
                ? 'Demo alerts and the demo case are present. Turn off to wipe them and run on a clean dataset.'
                : 'Clean dataset. Turn on to re-create the demo alerts and case.'}
            </div>
          </div>
          <Toggle checked={sampleData} disabled={sampleMut.isPending}
            onChange={(v) => sampleMut.mutate(v)} />
        </div>
      </div>
    </div>
  )
}

// Desktop: the REAL ingest surface, prefilled from live data (quality rule:
// machine-verified values are never hand-typed).
function IngestSection() {
  const { toast } = useUi()
  const qc = useQueryClient()
  const { data: status } = useServiceStatus()
  const { data: sources, isLoading } = useQuery({
    queryKey: ['webhook-sources'],
    queryFn: fetchWebhookSources,
  })
  // The rotated secret is shown ONCE (the API never returns stored secrets).
  const [revealed, setRevealed] = useState<{ name: string; secret: string } | null>(null)
  const rotateMut = useMutation({
    mutationFn: rotateWebhookSource,
    onSuccess: (res) => {
      setRevealed({ name: res.name, secret: res.secret })
      void qc.invalidateQueries({ queryKey: ['webhook-sources'] })
    },
    onError: (e) => toast(e instanceof Error ? e.message : 'rotate failed', 'error'),
  })

  const base = status?.status?.ingestAddr ? `http://${status.status.ingestAddr}` : 'http://127.0.0.1:8080'
  const list = sources ?? []

  return (
    <div className="space-y-3">
      <div className="card p-4">
        <CardTitle title="Alert ingestion" sub="EDRs and other tools PUSH signed alerts here. The listener is bound to 127.0.0.1 only - never reachable from the network." />
        {isLoading ? (
          <Skeleton className="h-20 w-full" />
        ) : (
          <div className="space-y-3">
            {list.map((src) => (
              <div key={src.id} className="rounded-lg border border-border p-3 space-y-2">
                <div className="flex items-center gap-2">
                  <span className="chip capitalize" style={{ background: 'var(--accent-soft)', color: 'var(--accent)' }}>{src.name}</span>
                  <span className="text-[11px] text-fg-subtle">HMAC secret: <span className="id-mono">{src.secretMasked}</span></span>
                  <div className="flex-1" />
                  <button className="btn btn-xs btn-secondary" disabled={rotateMut.isPending}
                    onClick={() => rotateMut.mutate(src.id)}>
                    <RefreshCw size={12} /> Rotate secret
                  </button>
                </div>
                <div className="flex gap-2">
                  <input className="input id-mono" readOnly
                    value={`POST ${base}/api/v1/ingest/webhook/${src.name}`}
                    onFocus={(e) => e.target.select()} />
                  <button className="btn btn-secondary shrink-0 btn-icon" aria-label="Copy ingest URL"
                    onClick={() => { void navigator.clipboard.writeText(`${base}/api/v1/ingest/webhook/${src.name}`); toast('Ingest URL copied', 'info') }}>
                    <Copy size={14} />
                  </button>
                </div>
              </div>
            ))}
            {list.length === 0 && <p className="text-[12px] text-fg-subtle">No webhook sources yet.</p>}
            <div className="rounded-md border border-border bg-panel-2 p-3 id-mono leading-5 text-fg-muted">
              <div className="text-fg-subtle mb-1 flex items-center gap-1.5"><Webhook size={12} /> accepted signatures</div>
              <div>X-Aegis-Signature: hex(HMAC-SHA256(secret, body)) - the EDR's scheme</div>
              <div>X-SOAR-Signature: t=&lt;unix&gt;,v1=hex(HMAC-SHA256(secret, t + "." + body))</div>
            </div>

            {/* Shown-once secret reveal (rotate response carries the full value). */}
            <Modal open={!!revealed} onClose={() => setRevealed(null)} title={`New secret for ${revealed?.name ?? ''}`}>
              <p className="text-[12.5px] text-fg-muted leading-5">
                Copy it now - it is shown <span className="font-semibold">only this once</span>. Stored secrets are
                never returned by the API again. Paste it into the sender's webhook configuration (e.g. the Aegis EDR).
              </p>
              <div className="mt-3 flex gap-2">
                <input className="input id-mono" readOnly value={revealed?.secret ?? ''} onFocus={(e) => e.target.select()} />
                <button className="btn btn-secondary shrink-0 btn-icon" aria-label="Copy secret"
                  onClick={() => { void navigator.clipboard.writeText(revealed?.secret ?? ''); toast('Secret copied', 'info') }}>
                  <Copy size={14} />
                </button>
              </div>
              <div className="flex justify-end mt-3">
                <button className="btn btn-primary" onClick={() => setRevealed(null)}>Done - I saved it</button>
              </div>
            </Modal>
          </div>
        )}
      </div>
    </div>
  )
}

function AuditSection() {
  const { data, isLoading } = useAudit(60)
  const { data: verify } = useAuditVerify()

  const verifyTone: Tone = verify === undefined ? 'neutral' : verify.valid ? 'success' : 'critical'

  const auditCols: Column<AuditRow>[] = [
    { key: 'ts', header: 'Time', width: '140px', sort: (a, b) => a.ts - b.ts, className: 'text-right',
      render: (e) => <span className="text-[12px] text-fg-subtle tabnum whitespace-nowrap">{fmtDateTime(e.ts)}</span> },
    { key: 'actor', header: 'Actor', render: (e) => <span className="text-[12.5px]">{e.actor}</span> },
    { key: 'action', header: 'Action', render: (e) => <span className="chip border-border bg-panel-2 text-fg-muted id-mono">{e.action}</span> },
    { key: 'target', header: 'Target', render: (e) => <span className="id-mono text-[12px] text-fg-muted max-w-[280px] truncate inline-block align-middle">{e.target}</span> },
    { key: 'rowHash', header: 'Row hash', render: (e) => <span className="id-mono text-fg-subtle">{e.rowHash.slice(0, 14)}...</span> },
  ]

  return (
    <div className="space-y-3">
      <div className="card p-4">
        <CardTitle title="Audit log" sub="Append-only, hash-chained. UPDATE and DELETE are rejected by a database trigger."
          right={
            <span className="chip" style={TONE_CHIP[verifyTone]}>
              {verify === undefined
                ? <LoaderCircle size={12} className="animate-spin" />
                : verify.valid ? <ShieldCheck size={12} /> : <CircleX size={12} />}
              {verify === undefined ? 'verifying...' : verify.valid ? `chain valid - ${verify.count} rows` : `TAMPERED: ${verify.brokeAt}`}
            </span>
          } />
        {isLoading ? (
          <Skeleton className="h-32 w-full" />
        ) : (
          <DataTable columns={auditCols} rows={data?.items ?? []} />
        )}
      </div>
      <p className="text-[11px] text-fg-subtle">
        Chain: each row hashes the hash of the row before it - any historical modification breaks verification.
      </p>
    </div>
  )
}

function ChannelsCard() {
  const { toast } = useUi()
  const qc = useQueryClient()
  const [addOpen, setAddOpen] = useState(false)
  const [testingId, setTestingId] = useState<string | null>(null)
  const { data, isLoading } = useQuery({ queryKey: ['channels'], queryFn: fetchChannels })
  const invalidate = () => void qc.invalidateQueries({ queryKey: ['channels'] })

  const createMut = useMutation({
    mutationFn: createChannel,
    onSuccess: () => { toast('Notification channel added'); invalidate(); setAddOpen(false) },
    onError: (e) => toast(e instanceof Error ? e.message : 'create failed', 'error'),
  })
  const delMut = useMutation({
    mutationFn: deleteChannel,
    onSuccess: () => { toast('Channel removed'); invalidate() },
    onError: () => toast('delete failed', 'error'),
  })
  const toggleMut = useMutation({
    mutationFn: (p: { id: string; enabled: boolean }) => setChannelEnabled(p.id, p.enabled),
    onSuccess: () => invalidate(),
    onError: () => toast('update failed', 'error'),
  })
  const testMut = useMutation({
    mutationFn: testChannel,
    onSuccess: () => toast('Test delivered - check Discord/Slack/your receiver'),
    onError: (e) => toast(e instanceof Error ? e.message : 'test delivery failed', 'error'),
  })

  const channels = data?.items ?? []
  return (
    <div className="card p-4">
      <CardTitle
        title="Alert notification channels"
        sub="Every ingested alert at or above a channel's minimum severity is pushed out automatically - Discord embeds, Slack text or generic JSON."
        right={<button className="btn btn-xs btn-primary" onClick={() => setAddOpen(true)}><Plus size={12} /> Add channel</button>}
      />
      {isLoading && <div className="text-[12px] text-fg-subtle">Loading channels...</div>}
      {!isLoading && channels.length === 0 && (
        <p className="text-[12px] text-fg-subtle">No channels configured yet - add your Discord webhook to get pushed every qualifying alert.</p>
      )}
      {channels.length > 0 && (
        <table className="w-full">
          <thead><tr className="border-b border-border">
            <th className="th">Name</th><th className="th">Kind</th><th className="th">Target</th><th className="th">Min severity</th><th className="th">Enabled</th><th className="th"></th>
          </tr></thead>
          <tbody>
            {channels.map((c) => (
              <tr key={c.id} className="border-b border-border/50 last:border-0">
                <td className="td font-medium">{c.name}</td>
                <td className="td"><span className="chip capitalize border-border bg-panel-2 text-fg-muted">{c.kind}</span></td>
                <td className="td id-mono text-[11px] text-fg-muted max-w-[280px] truncate">{c.targetUrl}</td>
                <td className="td capitalize text-fg-muted">{c.minSev}</td>
                <td className="td"><Toggle checked={c.enabled} onChange={(v) => toggleMut.mutate({ id: c.id, enabled: v })} /></td>
                <td className="td text-right">
                  <div className="flex gap-1 justify-end">
                    <button className="btn btn-xs btn-secondary" title="Send a test notification" disabled={testMut.isPending}
                      onClick={() => { setTestingId(c.id); testMut.mutateAsync(c.id).finally(() => setTestingId(null)) }}>
                      {testingId === c.id ? <LoaderCircle size={12} className="animate-spin" /> : <Send size={12} />} Test
                    </button>
                    <button className="btn btn-xs btn-ghost" title="Delete channel" aria-label={`Delete ${c.name}`} disabled={delMut.isPending} onClick={() => delMut.mutate(c.id)}>
                      <Trash2 size={12} />
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      <Modal open={addOpen} onClose={() => setAddOpen(false)} title="Add notification channel">
        <form onSubmit={(e) => {
          e.preventDefault()
          const fd = new FormData(e.target as HTMLFormElement)
          createMut.mutate({
            name: String(fd.get('name') || ''),
            kind: String(fd.get('kind') || ''),
            targetUrl: String(fd.get('targetUrl') || ''),
            minSeverity: String(fd.get('minSeverity') || 'high'),
          })
        }}>
          <Field label="Name"><input name="name" className="input" placeholder="SOC Discord" required /></Field>
          <Field label="Kind">
            <select name="kind" className="input" defaultValue="discord">
              <option value="discord">Discord (embed)</option>
              <option value="slack">Slack (text)</option>
              <option value="generic">Generic (JSON POST)</option>
            </select>
          </Field>
          <Field label="Webhook URL" hint="Discord: Server Settings → Integrations → Webhooks → Copy URL.">
            <input name="targetUrl" className="input id-mono" placeholder="https://discord.com/api/webhooks/..." required />
          </Field>
          <Field label="Minimum severity" hint="Alerts below this severity are not pushed to this channel.">
            <select name="minSeverity" className="input" defaultValue="high">
              <option value="info">info (everything)</option>
              <option value="low">low and above</option>
              <option value="medium">medium and above</option>
              <option value="high">high and above</option>
              <option value="critical">critical only</option>
            </select>
          </Field>
          <div className="flex justify-end gap-2 mt-3">
            <button type="button" className="btn btn-secondary" onClick={() => setAddOpen(false)}>Cancel</button>
            <button type="submit" className="btn btn-primary" disabled={createMut.isPending}>Add channel</button>
          </div>
        </form>
      </Modal>
    </div>
  )
}
