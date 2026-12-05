// App-wide error boundary: a render crash in one route must never blank
// the whole window. Offers recovery (reload) instead of a white screen.
import { Component, type ErrorInfo, type ReactNode } from 'react'

interface Props { children: ReactNode }
interface State { error: Error | null }

export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    // Render crashes are unexpected by definition — log for diagnosis.
    console.error('render crash:', error, info.componentStack)
  }

  render() {
    if (this.state.error) {
      return (
        <div className="min-h-[100dvh] flex items-center justify-center p-6">
          <div className="w-full max-w-[460px] rounded-xl border border-border bg-surface p-6">
            <h1 className="text-[16px] font-semibold" style={{ color: 'var(--sev-critical-fg)' }}>
              Something went wrong
            </h1>
            <p className="mt-1.5 text-[12.5px] text-fg-muted leading-5">
              The view crashed while rendering. Reloading restores it — your data is untouched.
            </p>
            <pre className="mt-3 rounded-lg border border-border p-2.5 text-[11px] id-mono overflow-auto max-h-32"
              style={{ background: 'var(--hover)' }}>
              {this.state.error.message}
            </pre>
            <button className="btn btn-primary mt-4" onClick={() => { this.setState({ error: null }); window.location.reload() }}>
              Reload
            </button>
          </div>
        </div>
      )
    }
    return this.props.children
  }
}
