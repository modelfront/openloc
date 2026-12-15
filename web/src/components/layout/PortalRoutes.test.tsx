import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'

// Each page is a stub naming itself, and the shell's chrome is left out:
// these tests are about which page an address reaches in a customer's app.
vi.mock('@/pages/portal/PortalPage', () => ({ default: () => <p>Portal page</p> }))
vi.mock('@/pages/ProjectList', () => ({ default: () => <p>Projects page</p> }))
vi.mock('@/pages/ProjectDetail', () => ({ default: () => <p>Project page</p> }))
vi.mock('@/components/editor/EditorRoutePage', () => ({ EditorRoutePage: () => <p>Editor page</p> }))
vi.mock('@/pages/SettingsPage', () => ({ default: () => <p>Settings page</p> }))
vi.mock('@/pages/MCPSettingsPage', () => ({ default: () => <p>MCP settings page</p> }))
vi.mock('@/pages/APIPage', () => ({ default: () => <p>API page</p> }))
vi.mock('@/pages/issues/IssuesPage', () => ({ default: () => <p>Issues page</p> }))
vi.mock('@/pages/AboutPage', () => ({ default: () => <p>About page</p> }))
vi.mock('@/components/OrgSwitcher', () => ({ OrgSwitcher: () => null }))
vi.mock('@/components/PaletteProvider', () => ({ PaletteProvider: () => null }))
vi.mock('./NavRail', () => ({ NavRail: () => null }))
vi.mock('./ThemeToggle', () => ({ ThemeToggle: () => null }))
vi.mock('./UserMenu', () => ({ UserMenu: () => null }))

import { PortalRoutes } from './PortalRoutes'
import { withQueryClient } from '@/test/query-client'

function Where() {
  return <span data-testid="path">{useLocation().pathname}{useLocation().search}</span>
}

describe('PortalRoutes', () => {
  it.each([
    ['/portal', '/portal', 'Portal page'],
    // The portal's AI chat tab opens MCP settings on one app's steps.
    ['/mcp-settings?attention=connect-chatgpt', '/mcp-settings?attention=connect-chatgpt', 'MCP settings page'],
    ['/ai-settings', '/mcp-settings', 'MCP settings page'],
    ['/settings', '/settings', 'Settings page'],
    // A customer's access keys are on the API page; an old link lands there.
    ['/api', '/api', 'API page'],
    ['/access-keys', '/api', 'API page'],
    ['/org/people', '/portal', 'Portal page'],
  ])('takes a customer from %s to %s', (from, to, page) => {
    render(
      <MemoryRouter initialEntries={[from]}>
        <PortalRoutes role="customer" />
        <Where />
      </MemoryRouter>,
      { wrapper: withQueryClient().wrapper },
    )
    expect(screen.getByText(page)).toBeInTheDocument()
    expect(screen.getByTestId('path')).toHaveTextContent(to)
  })
})
