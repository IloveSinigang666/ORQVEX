// Repair screen: the desktop UI's view when the background service is down.
// Polls fresh (never cached — recovery must be detected <1s), auto-starts
// the service once on mount, and offers a manual restart. App.tsx flips
// back to the app the moment useServiceStatus reports running.
import { useEffect, useRef, useState } from 'react'
import { invoke } from '@tauri-apps/api/core'
import { LoaderCircle, Play, RefreshCw, ServerOff } from 'lucide-react'
import { useServiceStatus } from '../../api/hooks'

export function RepairScreen() {
  const { data: status } = useServiceStatus()
  const [starting, setStarting] = useState(false)
  const [message, setMessage] = useState<string | null>(null)
  const autoTried = useRef(false)

  async function start() {
    setStarting(true)
    try {
      setMessage(await invoke<string>('start_service'))
    } catch (err) {
      // Rust command errors are human-readable already.
      setMessage(typeof err === 'string' ? err : err instanceof Error ? err.message : String(err))
    } finally {
      setStarting(false)
    }
  }

  // Auto-start once when we discover the service is down.
  useEffect(() => {
    if (autoTried.current || status?.running) return
    autoTried.current = true
    void start()
  }, [status?.running])

  return (
    <div className="min-h-[100dvh] flex items-center justify-center p-6">
      <div className="w-full max-w-[460px] rounded-xl border border-border bg-surface p-6 text-center">
        <div className="mx-auto w-11 h-11 rounded-full flex items-center justify-center mb-4"
          style={{ background: 'var(--sev-critical-bg)', color: 'var(--sev-critical-fg)' }}>
          <ServerOff size={20} />
        </div>
        <h1 className="text-[16px] font-semibold">SOAR service is not running</h1>
        <p className="mt-1.5 text-[12.5px] text-fg-muted leading-5">
          The dashboard talks to a local background service over a private pipe.
          It usually starts with the app — trying to bring it back up.
        </p>

        <div className="mt-4 rounded-lg border border-border px-3 py-2.5 text-left flex items-start gap-2.5"
          style={{ background: 'var(--hover)' }}>
          <LoaderCircle size={14} className="animate-spin mt-0.5 shrink-0 text-fg-subtle" />
          <div className="min-w-0 text-left">
            <div className="text-[12.5px] font-medium">Waiting for the service…</div>
            <div className="text-[11.5px] text-fg-subtle break-words">
              {status?.running ? 'service is back — opening…' : status?.reason ?? 'probing every second'}
            </div>
          </div>
        </div>

        {message && (
          <div className="mt-2.5 text-[11.5px] text-fg-subtle break-words" role="status">
            {message}
          </div>
        )}

        <div className="mt-5 flex items-center justify-center gap-2">
          <button onClick={() => void start()} disabled={starting}
            className="inline-flex items-center gap-2 h-9 px-4 rounded-lg text-[12.5px] font-medium cursor-pointer disabled:opacity-60"
            style={{ background: 'var(--accent)', color: '#fff' }}>
            <Play size={13} /> {starting ? 'Starting…' : 'Start service'}
          </button>
          <button onClick={() => setMessage('probe refresh requested — the status polls fresh every second')}
            className="inline-flex items-center gap-2 h-9 px-4 rounded-lg text-[12.5px] cursor-pointer border border-border text-fg-muted hover:text-fg">
            <RefreshCw size={13} /> Re-check
          </button>
        </div>
      </div>
    </div>
  )
}
