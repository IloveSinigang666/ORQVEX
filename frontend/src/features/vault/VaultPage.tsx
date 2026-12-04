import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { KeyRound, RotateCw, Plus, ShieldCheck, CircleAlert } from 'lucide-react'
import { useUi } from '../../stores/ui'
import { useCredentials } from '../../api/hooks'
import { createCredential, rotateCredential } from '../../api/endpoints'
import { DataTable, type Column } from '../../components/DataTable'
import { Modal, Field, PageHeader } from '../../components/ui'
import { fmtDateTime, fmtRel } from '../../lib/utils'
import type { CredentialRow } from '../../api/endpoints'

export function VaultPage() {
  const { session, toast } = useUi()
  const queryClient = useQueryClient()
  const { data, isLoading } = useCredentials()
  const [addOpen, setAddOpen] = useState(false)
  const [rotating, setRotating] = useState<string | null>(null)

  const role = session?.role ?? 'viewer'
  const canWrite = role === 'admin'

  const rotateMut = useMutation({
    mutationFn: (id: string) => rotateCredential(id),
    onSuccess: (res) => {
      toast(`Credential rotated - new masked value ${res.masked}`)
      void queryClient.invalidateQueries({ queryKey: ['credentials'] })
      void queryClient.invalidateQueries({ queryKey: ['audit'] })
    },
    onError: (e) => toast(e instanceof Error ? e.message : 'rotation failed', 'error'),
  })

  const columns: Column<CredentialRow>[] = [
    { key: 'name', header: 'Credential', sort: (a, b) => a.name.localeCompare(b.name),
      render: (c) => (
        <div className="flex items-center gap-2.5">
          <span className="flex items-center justify-center w-7 h-7 rounded-md border border-border bg-panel-2 text-fg-muted"><KeyRound size={13} /></span>
          <div>
            <div className="text-[13px] font-medium">{c.name}</div>
            <div className="text-[10.5px] text-fg-subtle">{c.type}</div>
          </div>
        </div>
      ) },
    { key: 'masked', header: 'Secret (masked - never returned by the API)', width: '260px',
      render: (c) => <span className="id-mono text-fg-muted">{c.masked}</span> },
    { key: 'lastRotated', header: 'Last rotated', width: '110px', sort: (a, b) => a.lastRotated - b.lastRotated, className: 'text-right',
      render: (c) => {
        const stale = Date.now() - c.lastRotated > 60 * 86_400_000
        return <span className="text-[12px] text-fg-subtle tabnum whitespace-nowrap" style={stale ? { color: 'var(--sev-warning-fg)' } : undefined} title={fmtDateTime(c.lastRotated)}>{fmtRel(c.lastRotated)}{stale ? ' - stale' : ''}</span>
      } },
    { key: 'lastUsed', header: 'Last used', width: '100px', className: 'text-right',
      render: (c) => <span className="text-[12px] text-fg-subtle tabnum whitespace-nowrap">{c.lastUsed ? fmtRel(c.lastUsed) : '-'}</span> },
    { key: 'actions', header: '', width: '110px',
      render: (c) => (
        <button className="btn btn-xs btn-secondary" disabled={!canWrite || rotating === c.id || rotateMut.isPending}
          onClick={async () => { setRotating(c.id); try { await rotateMut.mutateAsync(c.id) } finally { setRotating(null) } }}>
          <RotateCw size={11} className={rotating === c.id ? 'animate-spin' : ''} /> Rotate
        </button>
      ) },
  ]

  return (
    <div className="p-4 sm:p-6 space-y-4">
      <PageHeader
        title="Credential vault"
        description="AES-256-GCM envelope encryption; the master key lives outside the database. Secrets are write-only - the API returns masks, never values."
      >
        <button className="btn btn-primary" disabled={!canWrite} onClick={() => setAddOpen(true)}><Plus size={14} /> Add credential</button>
      </PageHeader>

      {!canWrite && (
        <div role="alert" className="rounded-md px-3 py-2 text-[12px] flex items-start gap-2"
          style={{ background: 'var(--sev-warning-bg)', border: '1px solid var(--sev-warning-border)', color: 'var(--sev-warning-fg)' }}>
          <CircleAlert size={14} className="shrink-0 mt-0.5" />
          Read-only view - role "{role}" cannot create or rotate credentials. RBAC is enforced server-side.
        </div>
      )}

      <div className="card px-3.5 py-2.5 flex items-start gap-2.5">
        <ShieldCheck size={15} className="shrink-0 mt-0.5" style={{ color: 'var(--sev-success-fg)' }} />
        <p className="text-[11.5px] text-fg-muted leading-4">
          Connectors resolve credentials by reference at call time - secret material never enters
          execution context, logs, or connector payloads. Rotation produces a new envelope; running
          executions keep their pinned playbook version.
        </p>
      </div>

      <div className="card">
        {isLoading ? <div className="p-4 text-[12px] text-fg-subtle">Loading vault...</div> : (
          <DataTable columns={columns} rows={data?.items ?? []} />
        )}
      </div>

      <AddModal open={addOpen} onClose={() => setAddOpen(false)} onDone={() => void queryClient.invalidateQueries({ queryKey: ['credentials'] })} />
    </div>
  )
}

function AddModal({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: () => void }) {
  const { toast } = useUi()
  const [name, setName] = useState('')
  const [type, setType] = useState('api_key')
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)

  return (
    <Modal open={open} onClose={onClose} title="Add credential">
      <form onSubmit={async (e) => {
        e.preventDefault()
        if (!name.trim() || secret.length < 8) return
        setBusy(true)
        try {
          const res = await createCredential(name.trim(), type, secret)
          toast(`Credential stored (envelope-encrypted) - masked ${res.masked}`)
          onDone()
          setName(''); setSecret('')
          onClose()
        } catch (err) {
          toast(err instanceof Error ? err.message : 'store failed', 'error')
        } finally {
          setBusy(false)
        }
      }}>
        <Field label="Display name"><input className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder="e.g. VirusTotal premium key" required /></Field>
        <Field label="Type">
          <select className="input" value={type} onChange={(e) => setType(e.target.value)}>
            <option value="api_key">API key</option><option value="oauth2">OAuth2 client</option>
            <option value="hmac_secret">HMAC secret</option><option value="basic">Basic auth</option>
          </select>
        </Field>
        <Field label="Secret value" hint="Encrypted at rest immediately after submission; never logged, never returned by the API.">
          <input className="input font-mono" type="password" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="paste secret (min 8 chars)" required minLength={8} />
        </Field>
        <div className="flex items-center justify-between mt-4">
          <span className="text-[10.5px] text-fg-subtle">encryption at rest (enforced)</span>
          <div className="flex gap-2">
            <button type="button" className="btn btn-secondary" onClick={onClose}>Cancel</button>
            <button type="submit" className="btn btn-primary" disabled={busy}>{busy ? 'Storing...' : 'Store in vault'}</button>
          </div>
        </div>
      </form>
    </Modal>
  )
}
