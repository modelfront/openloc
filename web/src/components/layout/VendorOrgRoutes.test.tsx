import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'

// Each page is a stub naming itself: these tests are about which page an
// address reaches.
vi.mock('@/pages/vendor-org/VendorProjectsPage', () => ({ default: () => <p>Projects page</p> }))
vi.mock('@/pages/vendor-org/VendorProjectPage', () => ({ default: () => <p>Project page</p> }))
vi.mock('@/pages/vendor-org/VendorTasksPage', () => ({ default: () => <p>Tasks page</p> }))
vi.mock('@/components/editor/EditorRoutePage', () => ({ EditorRoutePage: () => <p>Editor page</p> }))
vi.mock('@/pages/SettingsPage', () => ({ default: () => <p>Settings page</p> }))
vi.mock('@/pages/MCPSettingsPage', () => ({ default: () => <p>MCP settings page</p> }))
vi.mock('@/pages/vendor-org/VendorIntegrationsPage', () => ({ default: () => <p>Integrations page</p> }))
vi.mock('@/pages/integrations/IntegrationPage', () => ({ default: () => <p>Integration page</p> }))
vi.mock('@/pages/APIPage', () => ({ default: () => <p>API page</p> }))
vi.mock('@/pages/org/people/PeoplePage', () => ({ default: () => <p>People page</p> }))
vi.mock('@/pages/org/people/MemberPage', () => ({ default: () => <p>Member page</p> }))
vi.mock('@/pages/issues/IssuesPage', () => ({ default: () => <p>Issues page</p> }))
vi.mock('@/pages/DashboardsPage', () => ({ DashboardsPage: () => <p>Dashboards page</p>, DashboardsLanding: () => <p>Dashboards landing</p> }))
vi.mock('@/pages/PinnedDashboardPage', () => ({ PinnedDashboardPage: () => <p>Pinned page</p> }))
vi.mock('@/pages/DashboardPage', () => ({ DashboardPage: () => <p>Dashboard page</p> }))
vi.mock('@/pages/ChartPage', () => ({ ChartPage: () => <p>Chart page</p> }))
vi.mock('@/pages/SharedChartPage', () => ({ SharedChartPage: () => <p>Shared chart page</p> }))

import { VendorOrgRoutes } from './VendorOrgRoutes'

function Where() {
  return <span data-testid="path">{useLocation().pathname}</span>
}

function renderAt(path: string, role: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <VendorOrgRoutes role={role} />
      <Where />
    </MemoryRouter>,
  )
}

describe('VendorOrgRoutes', () => {
  it.each([
    ['admin', '/org', '/org/people/team', 'People page'],
    ['admin', '/org/people', '/org/people', 'People page'],
    ['admin', '/org/people/team/7', '/org/people/team/7', 'Member page'],
    ['admin', '/projects', '/projects', 'Projects page'],
    ['admin', '/memories', '/projects', 'Projects page'],
    ['admin', '/org/settings', '/projects', 'Projects page'],
    ['admin', '/mcp-settings', '/mcp-settings', 'MCP settings page'],
    ['admin', '/integrations', '/integrations', 'Integrations page'],
    ['project_manager', '/integrations', '/integrations', 'Integrations page'],
    ['linguist', '/integrations', '/tasks', 'Tasks page'],
    ['admin', '/integrations/claude-assistant', '/integrations/claude-assistant', 'Integration page'],
    ['project_manager', '/integrations/claude-assistant', '/integrations/claude-assistant', 'Integration page'],
    ['linguist', '/integrations/claude-assistant', '/tasks', 'Tasks page'],
    ['linguist', '/mcp-settings', '/mcp-settings', 'MCP settings page'],
    ['linguist', '/ai-settings', '/mcp-settings', 'MCP settings page'],
    ['linguist', '/api', '/api', 'API page'],
    ['linguist', '/access-keys', '/api', 'API page'],
    ['admin', '/projects/new', '/projects', 'Projects page'],
    ['admin', '/projects/12', '/projects/12', 'Project page'],
    ['project_manager', '/tasks/queue', '/tasks/queue', 'Tasks page'],
    ['project_manager', '/tasks/all', '/tasks/all', 'Tasks page'],
    ['linguist', '/tasks/queue', '/tasks', 'Tasks page'],
    ['linguist', '/projects/12', '/tasks', 'Tasks page'],
    ['linguist', '/projects/12/jobs/9/edit', '/projects/12/jobs/9/edit', 'Editor page'],
    ['project_manager', '/projects/12/edit', '/projects/12/edit', 'Editor page'],
    ['project_manager', '/org', '/projects', 'Projects page'],
    ['project_manager', '/tasks', '/tasks', 'Tasks page'],
    ['linguist', '/', '/tasks', 'Tasks page'],
    ['linguist', '/projects', '/tasks', 'Tasks page'],
    ['linguist', '/org', '/tasks', 'Tasks page'],
    ['linguist', '/settings', '/settings', 'Settings page'],
    ['linguist', '/issues', '/issues', 'Issues page'],
    ['admin', '/dashboards', '/dashboards', 'Dashboards landing'],
    ['project_manager', '/dashboards/organization', '/dashboards/organization', 'Dashboards page'],
    ['project_manager', '/dashboards/mine', '/dashboards/mine', 'Dashboards page'],
    ['project_manager', '/dashboards/pinned/3', '/dashboards/pinned/3', 'Pinned page'],
    ['project_manager', '/dashboards/7', '/dashboards/7', 'Dashboard page'],
    ['admin', '/dashboards/7/charts/4', '/dashboards/7/charts/4', 'Chart page'],
    ['linguist', '/dashboards', '/tasks', 'Tasks page'],
    ['linguist', '/dashboards/7', '/tasks', 'Tasks page'],
    ['linguist', '/shared/charts/abc', '/shared/charts/abc', 'Shared chart page'],
  ])('sends a %s opening %s to %s', (role, from, to, page) => {
    renderAt(from, role)
    expect(screen.getByTestId('path')).toHaveTextContent(new RegExp(`^${to}$`))
    expect(screen.getByText(page)).toBeInTheDocument()
  })
})
