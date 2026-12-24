import { ReactNode, useState } from 'react'
import { useNavigate, useLocation } from 'react-router-dom'
import { BarChart2, Layers, Radio, Settings, Flag, Lightbulb, GitBranch, Video, PlugZap, Globe, Bot, FileText } from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useProjects } from '../../lib/projects'
import { type Project } from '../../lib/api'
import { C } from '../../lib/theme'
import { TopNav } from './TopNav'
import { BottomTabBar } from './BottomTabBar'
import { MoreSheet } from './MoreSheet'
import { ShellStyles } from './ShellStyles'
import { useIambarn, useRememberProject } from './shellHooks'

interface ShellProps {
  children: ReactNode
  projectId?: string
  projectName?: string  // display name for current project (optional, derived from context if omitted)
  /** Override the list of projects shown in the picker (defaults to context). */
  projects?: Project[]
}

// mainNavLinks are the top navigation links. A project scoped page links to
// the selected project when there is one.
function mainNavLinks(projectId?: string) {
  const scoped = (path: string) => (projectId ? `/${path}/${projectId}` : `/${path}`)
  return [
    { to: '/overview', label: 'All Projects', icon: <Globe size={16} /> },
    { to: scoped('dashboard'), label: 'Overview', icon: <BarChart2 size={16} /> },
    { to: scoped('pages'), label: 'Pages', icon: <FileText size={16} /> },
    { to: scoped('flows'), label: 'Flows', icon: <GitBranch size={16} /> },
    { to: scoped('funnels'), label: 'Funnels', icon: <Layers size={16} /> },
    { to: scoped('flags'), label: 'Flags', icon: <Flag size={16} /> },
    { to: scoped('insights'), label: 'Insights', icon: <Lightbulb size={16} /> },
    { to: scoped('live'), label: 'Live', icon: <Radio size={16} /> },
    { to: scoped('sessions'), label: 'Sessions', icon: <Video size={16} /> },
    { to: scoped('agents'), label: 'Agents', icon: <Bot size={16} /> },
    { to: '/integrations', label: 'Integrations', icon: <PlugZap size={16} /> },
    { to: '/settings', label: 'Settings', icon: <Settings size={16} /> },
  ]
}

export default function Shell({ children, projectId, projectName, projects: projectsProp }: ShellProps) {
  const { logout } = useAuth()
  const { projects: ctxProjects } = useProjects()
  const navigate = useNavigate()
  const location = useLocation()
  const [userMenuOpen, setUserMenuOpen] = useState(false)
  const [moreSheetOpen, setMoreSheetOpen] = useState(false)

  useRememberProject(projectId)
  const { cfg: iambarnCfg, ready: iambarnReady } = useIambarn()

  const projects = projectsProp ?? ctxProjects

  // Derive display name from context if not explicitly provided
  const resolvedProjectName =
    projectName ?? (projectId ? projects.find((p) => p.id === projectId)?.name : undefined)

  const handleLogout = async () => {
    await logout()
    navigate('/')
  }

  const navLinks = mainNavLinks(projectId)

  const isActive = (to: string) => {
    const base = to.split('/')[1]
    return location.pathname.includes(`/${base}`)
  }

  return (
    <div style={{ minHeight: '100vh', width: '100%', background: C.bg, color: C.text, fontFamily: 'system-ui, -apple-system, sans-serif', overflowX: 'hidden' }}>
      <TopNav
        projectId={projectId}
        resolvedProjectName={resolvedProjectName}
        projects={projects}
        navLinks={navLinks}
        userMenuOpen={userMenuOpen}
        onUserMenuToggle={() => setUserMenuOpen((v) => !v)}
        iambarn={iambarnCfg}
        iambarnReady={iambarnReady}
        onLogout={handleLogout}
        isActive={isActive}
      />

      {/* Content */}
      <main className="shell-main" style={{ width: '100%', boxSizing: 'border-box' }}>
        <div style={{ maxWidth: 1280, margin: '0 auto', padding: '1.5rem 1rem', width: '100%', boxSizing: 'border-box' }}>
          {children}
        </div>
      </main>

      <BottomTabBar
        projectId={projectId}
        onMoreOpen={() => setMoreSheetOpen(true)}
        isActive={isActive}
      />

      {moreSheetOpen && (
        <MoreSheet
          projectId={projectId}
          projects={projects}
          iambarn={iambarnCfg}
          iambarnReady={iambarnReady}
          onClose={() => setMoreSheetOpen(false)}
          onLogout={handleLogout}
        />
      )}

      <ShellStyles />
    </div>
  )
}
