import type { ReactNode } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import PortalPage from '@/pages/portal/PortalPage'
import ProjectList from '@/pages/ProjectList'
import ProjectDetail from '@/pages/ProjectDetail'
import { REQUESTER_PROJECT_TABS } from '@/lib/customer-project-tabs'
import { EditorRoutePage } from '@/components/editor/EditorRoutePage'
import SettingsPage from '@/pages/SettingsPage'
import MCPSettingsPage from '@/pages/MCPSettingsPage'
import APIPage from '@/pages/APIPage'
import { API_PAGE_PATH } from '@/lib/portal'
import { translateOnly } from '@/lib/portal-host'
import IssuesPage from '@/pages/issues/IssuesPage'
import AboutPage from '@/pages/AboutPage'
import { OrgSwitcher } from '@/components/OrgSwitcher'
import { NavRail } from './NavRail'
import { ThemeToggle } from './ThemeToggle'
import { HeaderDecorations, HeaderIcons } from './HeaderDecorations'
import { UserMenu } from './UserMenu'
import { AppFrame } from './AppFrame'

/**
 * The customer's app: the nav rail with Portal, Projects and API, and a slim top
 * bar (the workspace switcher, theme and the account menu). Their projects
 * are their own portal file requests, read-only on the Files, Analyses,
 * Workflow, Settings and History tabs; the CAT editor opens on their own
 * requests. Personal settings, the API page (access keys), MCP settings (connecting an AI
 * app to the portal over MCP), reported issues and About stay; every other
 * address goes to the portal. The server refuses the rest
 * of the API to customers; this only keeps the UI off pages that would fail.
 * The docs have their own frame, routed before this shell.
 *
 * On the Portal's own host an owner, admin or project manager gets this shell
 * too, with the Translate page and the personal pages: no projects, no editor.
 */
export function PortalRoutes({ role, banners }: { role: string; banners?: ReactNode }) {
  const projects = !translateOnly(role)
  return (
    <AppFrame banners={banners} data-testid="portal-shell">
      <NavRail role={role} isPlatformAdmin={false} />
      <div className="flex-1 flex flex-col min-w-0">
        <header className="relative isolate h-12 shrink-0 border-b border-gray-200 dark:border-gray-800 bg-card flex items-center gap-3 pl-2 pr-4">
          <HeaderDecorations />
          <div className="min-w-0">
            <OrgSwitcher />
          </div>
          <HeaderIcons />
          <ThemeToggle />
          <UserMenu role={role} />
        </header>
        <main className="flex-1 overflow-y-auto [scrollbar-gutter:stable] [--scroll-inset-top:--spacing(6)] pt-(--scroll-inset-top)">
          <Routes>
            <Route path="/portal" element={<PortalPage />} />
            {projects && (
              <>
                <Route path="/projects" element={<ProjectList />} />
                <Route path="/projects/:projectId" element={<ProjectDetail customer />} />
                {REQUESTER_PROJECT_TABS.map(tab => (
                  <Route key={tab} path={`/projects/:projectId/${tab}`} element={<ProjectDetail customer />} />
                ))}
                <Route path="/projects/:projectId/jobs/:jobId/edit" element={<EditorRoutePage kind="file" />} />
              </>
            )}
            <Route path="/settings" element={<SettingsPage customer />} />
            <Route path="/mcp-settings" element={<MCPSettingsPage />} />
            <Route path="/api" element={<APIPage />} />
            <Route path="/access-keys" element={<Navigate to={API_PAGE_PATH} replace />} />
            <Route path="/ai-settings" element={<Navigate to="/mcp-settings" replace />} />
            <Route path="/issues" element={<IssuesPage />} />
            <Route path="/issues/:issueId" element={<IssuesPage />} />
            <Route path="/about" element={<AboutPage />} />
            <Route path="*" element={<Navigate to="/portal" replace />} />
          </Routes>
        </main>
      </div>
    </AppFrame>
  )
}
