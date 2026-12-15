import { Routes, Route, Navigate, useParams } from 'react-router-dom'
import VendorProjectsPage from '@/pages/vendor-org/VendorProjectsPage'
import VendorProjectPage from '@/pages/vendor-org/VendorProjectPage'
import VendorTasksPage from '@/pages/vendor-org/VendorTasksPage'
import VendorIntegrationsPage from '@/pages/vendor-org/VendorIntegrationsPage'
import IntegrationPage from '@/pages/integrations/IntegrationPage'
import SettingsPage from '@/pages/SettingsPage'
import MCPSettingsPage from '@/pages/MCPSettingsPage'
import APIPage from '@/pages/APIPage'
import { API_PAGE_PATH } from '@/lib/portal'
import PeoplePage from '@/pages/org/people/PeoplePage'
import MemberPage from '@/pages/org/people/MemberPage'
import { ORG_TEAM_PATH } from '@/pages/org/org-paths'
import IssuesPage from '@/pages/issues/IssuesPage'
import NotificationsPage from '@/pages/NotificationsPage'
import AboutPage from '@/pages/AboutPage'
import { EditorRoutePage } from '@/components/editor/EditorRoutePage'
import { DashboardsPage, DashboardsLanding } from '@/pages/DashboardsPage'
import { PinnedDashboardPage } from '@/pages/PinnedDashboardPage'
import { DashboardPage } from '@/pages/DashboardPage'
import { ChartPage } from '@/pages/ChartPage'
import { SharedChartPage } from '@/pages/SharedChartPage'
import { isAdminRole, isLinguistRole } from '@/lib/roles'

/**
 * The pages of a vendor org. Admins manage members; admins and project
 * managers see the client's Projects that sent the vendor work, assign its
 * Tasks and keep Dashboards of their people's work; linguists see their own
 * Tasks and a chart someone shared with them; admins and project managers
 * keep the assistant's keys on Integrations, each Assistant integration on
 * its own page as in a client org; everyone keeps their personal
 * settings, MCP settings, the API page (their access keys) and their reported issues. Every other
 * address goes home. The server refuses the rest of the API to vendor orgs;
 * this only keeps the UI off pages that would fail.
 */
/** A project page only for a numeric id: `/projects/new` and the like go home. */
function ProjectRoute({ home }: { home: string }) {
  const { projectId } = useParams()
  return /^\d+$/.test(projectId ?? '') ? <VendorProjectPage /> : <Navigate to={home} replace />
}

export function VendorOrgRoutes({ role }: { role: string }) {
  const linguist = isLinguistRole(role)
  const home = linguist ? '/tasks' : '/projects'
  const goHome = <Navigate to={home} replace />
  return (
    <Routes>
      <Route path="/tasks" element={<VendorTasksPage />} />
      <Route path="/tasks/answer" element={linguist ? goHome : <VendorTasksPage />} />
      <Route path="/tasks/queue" element={linguist ? goHome : <VendorTasksPage />} />
      <Route path="/tasks/sent-back" element={linguist ? goHome : <VendorTasksPage />} />
      <Route path="/tasks/ready" element={linguist ? goHome : <VendorTasksPage />} />
      <Route path="/tasks/all" element={linguist ? goHome : <VendorTasksPage />} />
      <Route path="/projects" element={linguist ? goHome : <VendorProjectsPage />} />
      <Route path="/projects/:projectId" element={linguist ? goHome : <ProjectRoute home={home} />} />
      <Route path="/projects/:projectId/analyses" element={linguist ? goHome : <ProjectRoute home={home} />} />
      {/* The client's job, for the member who holds its task; the server
          opens only what that task grants. */}
      <Route path="/projects/:projectId/jobs/:jobId/edit" element={<EditorRoutePage kind="file" />} />
      <Route path="/projects/:projectId/edit" element={<EditorRoutePage kind="scope" />} />
      <Route path="/dashboards" element={linguist ? goHome : <DashboardsLanding />} />
      <Route path="/dashboards/pinned" element={linguist ? goHome : <DashboardsPage />} />
      <Route path="/dashboards/pinned/:pinnedId" element={linguist ? goHome : <PinnedDashboardPage />} />
      <Route path="/dashboards/organization" element={linguist ? goHome : <DashboardsPage />} />
      <Route path="/dashboards/mine" element={linguist ? goHome : <DashboardsPage />} />
      <Route path="/dashboards/:dashboardId" element={linguist ? goHome : <DashboardPage />} />
      <Route path="/dashboards/:dashboardId/charts/:chartId" element={linguist ? goHome : <ChartPage />} />
      <Route path="/shared/charts/:token" element={<SharedChartPage />} />
      <Route path="/org" element={isAdminRole(role) ? <Navigate to={ORG_TEAM_PATH} replace /> : goHome} />
      <Route path="/org/people" element={isAdminRole(role) ? <PeoplePage /> : goHome} />
      <Route path="/org/people/team" element={isAdminRole(role) ? <PeoplePage /> : goHome} />
      <Route path="/org/people/team/:userId" element={isAdminRole(role) ? <MemberPage /> : goHome} />
      <Route path="/settings" element={<SettingsPage />} />
      <Route path="/integrations" element={linguist ? goHome : <VendorIntegrationsPage />} />
      <Route path="/integrations/:integrationId" element={linguist ? goHome : <IntegrationPage />} />
      <Route path="/mcp-settings" element={<MCPSettingsPage />} />
      <Route path="/ai-settings" element={<Navigate to="/mcp-settings" replace />} />
      <Route path="/api" element={<APIPage />} />
      <Route path="/access-keys" element={<Navigate to={API_PAGE_PATH} replace />} />
      <Route path="/about" element={<AboutPage />} />
      <Route path="/issues" element={<IssuesPage />} />
      <Route path="/issues/:issueId" element={<IssuesPage />} />
      {/* Notifications: every member, their own. */}
      <Route path="/notifications" element={<NotificationsPage />} />
      <Route path="*" element={goHome} />
    </Routes>
  )
}
