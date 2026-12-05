import { useEffect } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { useUi } from './stores/ui'
import { getToken, clearTokens } from './api/client'
import { fetchMe, fetchNotifications } from './api/endpoints'
import { isDesktop } from './api/transport'
import { useServiceStatus } from './api/hooks'
import { useToastWatcher } from './lib/toastWatcher'
import { AppShell } from './components/shell/AppShell'
import { ErrorBoundary } from './components/ErrorBoundary'
import { LoginPage } from './features/login/LoginPage'
import { RepairScreen } from './features/service/RepairScreen'
import { OverviewPage } from './features/overview/OverviewPage'
import { AlertsPage } from './features/alerts/AlertsPage'
import { IncidentsPage } from './features/incidents/IncidentsPage'
import { TasksApprovalsPage } from './features/tasks/TasksApprovalsPage'
import { PlaybooksPage } from './features/playbooks/PlaybooksPage'
import { BuilderPage } from './features/builder/BuilderPage'
import { ExecutionsPage } from './features/executions/ExecutionsPage'
import { IntegrationsPage } from './features/integrations/IntegrationsPage'
import { VaultPage } from './features/vault/VaultPage'
import { AnalyticsPage } from './features/analytics/AnalyticsPage'
import { ReportsPage } from './features/reports/ReportsPage'
import { SettingsPage } from './features/settings/SettingsPage'
import { LoaderCircle } from 'lucide-react'

export default function App() {
  const session = useUi((s) => s.session)
  const setSession = useUi((s) => s.setSession)
  const desktop = isDesktop()
  const hasToken = !!getToken()

  // Desktop: the background service injects the session JWT per request -
  // no login screen exists. Service health is polled fresh every second;
  // when it is down, the repair screen takes over until it returns.
  const serviceQuery = useServiceStatus()
  const serviceUp = desktop ? !!serviceQuery.data?.running : true

  const meQuery = useQuery({
    queryKey: ['me', serviceUp],
    queryFn: fetchMe,
    enabled: desktop || hasToken,
    retry: false,
    staleTime: Infinity,
  })

  useEffect(() => {
    if (meQuery.data) {
      if (!session || session.id !== meQuery.data.id) setSession(meQuery.data)
    }
  }, [meQuery.data, session, setSession])

  // OS toasts (desktop): new unread notifications surface while the window
  // is hidden to the tray or unfocused; approvals always toast.
  const notifQuery = useQuery({
    queryKey: ['notifications'],
    queryFn: fetchNotifications,
    enabled: desktop && !!session,
    refetchInterval: 5_000,
  })
  useToastWatcher(
    notifQuery.data?.map((n) => ({
      id: n.id, title: n.title, body: n.body, kind: n.kind, read: n.read,
      ts: Date.parse(n.createdAt) || 0,
    })),
    desktop && !!session,
  )

  // Desktop: service down → repair screen (auto-retry + auto-start).
  if (desktop && !serviceUp) {
    return <RepairScreen />
  }

  // Web: no token, or the token was rejected → login screen.
  if (!desktop && (!hasToken || meQuery.isError)) {
    if (meQuery.isError) clearTokens()
    return <LoginPage />
  }

  // Session still resolving → splash.
  if (!session) {
    return (
      <div className="min-h-[100dvh] flex items-center justify-center gap-3 text-fg-subtle">
        <LoaderCircle size={18} className="animate-spin" />
        <span className="text-[13px]">{desktop ? 'Connecting to the SOAR service…' : 'Restoring session…'}</span>
      </div>
    )
  }

  return (
    <ErrorBoundary>
    <Routes>
      <Route element={<AppShell />}>
        <Route index element={<OverviewPage />} />
        <Route path="alerts" element={<AlertsPage />} />
        <Route path="incidents" element={<IncidentsPage />} />
        <Route path="incidents/:id" element={<IncidentsPage />} />
        <Route path="tasks" element={<TasksApprovalsPage />} />
        <Route path="playbooks" element={<PlaybooksPage />} />
        <Route path="builder" element={<BuilderPage />} />
        <Route path="executions" element={<ExecutionsPage />} />
        <Route path="integrations" element={<IntegrationsPage />} />
        <Route path="vault" element={<VaultPage />} />
        <Route path="analytics" element={<AnalyticsPage />} />
        <Route path="reports" element={<ReportsPage />} />
        <Route path="settings" element={<SettingsPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
    </ErrorBoundary>
  )
}
