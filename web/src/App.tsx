import { BrowserRouter, Routes, Route, Navigate, useLocation } from 'react-router-dom'
import { ReactNode, useEffect, useState } from 'react'
import { AuthProvider, useAuth } from './lib/auth'
import { ProjectProvider, useProjects, useEffectiveProjectId } from './lib/projects'
import Landing from './pages/Landing'
import Login from './pages/Login'
import Dashboard from './pages/Dashboard'
import Funnels from './pages/Funnels'
import Live from './pages/Live'
import Settings from './pages/Settings'
import Account from './pages/Account'
import IntegrationHealth from './pages/IntegrationHealth'
import Flags from './pages/Flags'
import FlagUsage from './pages/FlagUsage'
import Insights from './pages/Insights'
import Flows from './pages/Flows'
import Pages from './pages/Pages'
import PageDetail from './pages/PageDetail'
import Visitors from './pages/Visitors'
import Visitor from './pages/Visitor'
import Sessions from './pages/Sessions'
import Agents from './pages/Agents'
import Overview from './pages/Overview'
import OverviewEvents from './pages/OverviewEvents'
import OverviewFunnels from './pages/OverviewFunnels'
import EventMapping from './pages/EventMapping'
import FirstRunWizard from './components/wizards/FirstRunWizard'
import { ErrorBoundary } from './components/ui/ErrorBoundary'
import { trackPageView } from './lib/analytics'
import { FullPageSpinner } from './components/ui/FullPageSpinner'

function ProtectedRoute({ children }: { children: ReactNode }) {
  const { user, isLoading } = useAuth()
  const location = useLocation()

  if (isLoading) {
    return <FullPageSpinner />
  }

  if (!user) {
    const wanted = encodeURIComponent(location.pathname + location.search)
    return <Navigate to={`/login?return_to=${wanted}`} replace />
  }

  return <>{children}</>
}

function RootRedirect() {
  const { user, isLoading } = useAuth()

  if (isLoading) {
    return <FullPageSpinner />
  }

  // Authenticated users skip the marketing landing and go straight to their
  // dashboard. Reuse DefaultProjectRoute so they land on /dashboard/<projectId>
  // when a default/last-visited project is known, rather than bouncing through
  // a generic /dashboard hop.
  if (user) {
    return <AuthedHome />
  }

  return <Landing />
}

// AuthedHome decides where a logged-in user landing on "/" goes: the
// cross-project Overview when they have projects, or the Dashboard's
// create-project onboarding empty state when they have none.
function AuthedHome() {
  const { projects, isLoading } = useProjects()

  if (isLoading) {
    return <FullPageSpinner />
  }

  if (projects.length === 0) {
    // No projects yet — Dashboard renders the create-project empty state.
    return <Dashboard />
  }

  return <Navigate to="/overview" replace />
}

function DefaultProjectRoute({ base }: { base: string }) {
  const { projects, isLoading } = useProjects()
  // Priority: last-visited > explicit default > first project. Shared with
  // every project-aware page so the landing redirect and those pages can never
  // disagree about which project "current" means.
  const target = useEffectiveProjectId()

  if (isLoading) {
    return <FullPageSpinner />
  }

  if (projects.length === 0) {
    // No projects yet — render Dashboard which handles the empty/create-project state
    return <Dashboard />
  }

  return <Navigate to={`${base}/${target}`} replace />
}

function PageTracker() {
  const location = useLocation()
  useEffect(() => {
    trackPageView()
  }, [location.pathname])
  return null
}

function AppRoutes() {
  const { user } = useAuth()
  const { refetch } = useProjects()
  const [wizardDismissed, setWizardDismissed] = useState(false)

  // Show wizard if user is logged in but has no projects (has_projects === false)
  const showWizard = user && user.has_projects === false && !wizardDismissed

  return (
    <>
      <PageTracker />
      {showWizard && (
        <FirstRunWizard onComplete={() => { refetch(); setWizardDismissed(true) }} />
      )}
      <Routes>
        <Route path="/" element={<RootRedirect />} />
        <Route path="/login" element={<Login />} />
        {/* Cross-project (instance-wide) surfaces — not project-scoped. */}
        <Route path="/overview" element={<ProtectedRoute><Overview /></ProtectedRoute>} />
        <Route path="/overview/events" element={<ProtectedRoute><OverviewEvents /></ProtectedRoute>} />
        <Route path="/overview/funnels" element={<ProtectedRoute><OverviewFunnels /></ProtectedRoute>} />
        <Route path="/event-mapping" element={<ProtectedRoute><EventMapping /></ProtectedRoute>} />
        <Route
          path="/dashboard"
          element={<ProtectedRoute><DefaultProjectRoute base="/dashboard" /></ProtectedRoute>}
        />
        <Route
          path="/dashboard/:projectId"
          element={<ProtectedRoute><Dashboard /></ProtectedRoute>}
        />
        <Route
          path="/funnels"
          element={<ProtectedRoute><DefaultProjectRoute base="/funnels" /></ProtectedRoute>}
        />
        <Route
          path="/funnels/:projectId"
          element={<ProtectedRoute><Funnels /></ProtectedRoute>}
        />
        <Route
          path="/flags"
          element={<ProtectedRoute><DefaultProjectRoute base="/flags" /></ProtectedRoute>}
        />
        <Route
          path="/flags/:projectId"
          element={<ProtectedRoute><Flags /></ProtectedRoute>}
        />
        <Route
          path="/flags/:projectId/usage"
          element={<ProtectedRoute><FlagUsage /></ProtectedRoute>}
        />
        <Route
          path="/insights"
          element={<ProtectedRoute><DefaultProjectRoute base="/insights" /></ProtectedRoute>}
        />
        <Route
          path="/insights/:projectId"
          element={<ProtectedRoute><Insights /></ProtectedRoute>}
        />
        <Route
          path="/flows"
          element={<ProtectedRoute><DefaultProjectRoute base="/flows" /></ProtectedRoute>}
        />
        <Route
          path="/flows/:projectId"
          element={<ProtectedRoute><Flows /></ProtectedRoute>}
        />
        <Route
          path="/pages"
          element={<ProtectedRoute><DefaultProjectRoute base="/pages" /></ProtectedRoute>}
        />
        <Route
          path="/pages/:projectId"
          element={<ProtectedRoute><Pages /></ProtectedRoute>}
        />
        <Route
          path="/pages/:projectId/view"
          element={<ProtectedRoute><PageDetail /></ProtectedRoute>}
        />
        <Route
          path="/pages/:projectId/visitors"
          element={<ProtectedRoute><Visitors /></ProtectedRoute>}
        />
        <Route
          path="/pages/:projectId/visitor"
          element={<ProtectedRoute><Visitor /></ProtectedRoute>}
        />
        <Route
          path="/live"
          element={<ProtectedRoute><DefaultProjectRoute base="/live" /></ProtectedRoute>}
        />
        <Route
          path="/live/:projectId"
          element={<ProtectedRoute><Live /></ProtectedRoute>}
        />
        <Route
          path="/sessions"
          element={<ProtectedRoute><DefaultProjectRoute base="/sessions" /></ProtectedRoute>}
        />
        <Route
          path="/sessions/:projectId"
          element={<ProtectedRoute><Sessions /></ProtectedRoute>}
        />
        <Route
          path="/agents"
          element={<ProtectedRoute><DefaultProjectRoute base="/agents" /></ProtectedRoute>}
        />
        <Route
          path="/agents/:projectId"
          element={<ProtectedRoute><Agents /></ProtectedRoute>}
        />
        <Route
          path="/integrations"
          element={<ProtectedRoute><IntegrationHealth /></ProtectedRoute>}
        />
        <Route
          path="/settings"
          element={<ProtectedRoute><Settings /></ProtectedRoute>}
        />
        <Route
          path="/account"
          element={<ProtectedRoute><Account /></ProtectedRoute>}
        />
      </Routes>
    </>
  )
}

function App() {
  return (
    <ErrorBoundary>
      <BrowserRouter>
        <AuthProvider>
          <ProjectProvider>
            <AppRoutes />
          </ProjectProvider>
        </AuthProvider>
      </BrowserRouter>
    </ErrorBoundary>
  )
}

export default App
