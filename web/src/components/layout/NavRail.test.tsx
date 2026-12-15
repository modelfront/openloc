import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Code } from 'lucide-react'
import { NavRail, navItemsForRole } from './NavRail'
import { expectTooltip } from '@/test/tooltip'

// The role switcher fetches the dev role list, which is not what these tests
// are about.
vi.mock('../RoleSwitcher', () => ({ RoleSwitcher: () => <div>Role switcher</div> }))

const readyCount = vi.fn()
const returnedCount = vi.fn()
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  getVendorReadyCount: () => readyCount(),
  getVendorReturnedCount: () => returnedCount(),
  getVendorAnswerCount: () => Promise.resolve(0),
}))

function withQueries({ children }: { children: React.ReactNode }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>
}

const EDITOR_PATH = '/projects/7/jobs/42/edit'

function renderRail(path: string, role = 'admin', isPlatformAdmin = false) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <NavRail role={role} isPlatformAdmin={isPlatformAdmin} />
    </MemoryRouter>,
    { wrapper: withQueries },
  )
}

describe('navItemsForRole', () => {
  it('gives a customer Portal, Projects and API, no Tasks', () => {
    expect(navItemsForRole('customer', false).map(i => i.label)).toEqual(['Portal', 'Projects', 'API'])
  })

  it('gives a linguist Tasks and API only', () => {
    expect(navItemsForRole('linguist', false).map(i => i.label)).toEqual(['Tasks', 'API'])
  })

  it.each(['owner', 'admin', 'project_manager'])('gives %s File configurations right after QA profiles', role => {
    const items = navItemsForRole(role, false)
    const labels = items.map(i => i.label)
    expect(labels.indexOf('File configurations')).toBe(labels.indexOf('QA profiles') + 1)
    expect(items.find(i => i.label === 'File configurations')).toMatchObject({ to: '/file-configurations', guide: 'nav.file_configurations' })
  })

  it('keeps File configurations from a linguist', () => {
    expect(navItemsForRole('linguist', false).map(i => i.label)).not.toContain('File configurations')
  })

  it('appends the operator console only for a platform admin', () => {
    expect(navItemsForRole('admin', false).map(i => i.label)).not.toContain('Organizations')
    expect(navItemsForRole('admin', true).map(i => i.label)).toContain('Organizations')
  })

  // The API page holds every role's own access keys.
  it.each(['owner', 'admin', 'project_manager', 'linguist', 'customer'])('ends a %s rail with API', role => {
    expect(navItemsForRole(role, false).at(-1)).toMatchObject({ label: 'API', to: '/api', guide: 'nav.api' })
  })

  // API wears the same icon as the Developers link and the API chip.
  it('shows API with the code icon', () => {
    expect(navItemsForRole('owner', false).at(-1)?.icon).toBe(Code)
  })

  it('keeps API just before the operator console', () => {
    expect(navItemsForRole('admin', true).map(i => i.label).slice(-2)).toEqual(['API', 'Organizations'])
  })

  // Integrations holds the vendor org's assistant keys.
  it.each(['admin', 'project_manager'])('gives a vendor org %s Projects, Tasks, Integrations and Dashboards only', role => {
    expect(navItemsForRole(role, false, true).map(i => i.label)).toEqual(['Projects', 'Tasks', 'Integrations', 'Dashboards', 'API'])
  })

  it('gives a vendor org linguist Tasks and API only', () => {
    expect(navItemsForRole('linguist', false, true).map(i => i.label)).toEqual(['Tasks', 'API'])
  })

  it('keeps the operator console out of a vendor org', () => {
    expect(navItemsForRole('admin', true, true).map(i => i.label)).toEqual(['Projects', 'Tasks', 'Integrations', 'Dashboards', 'API'])
  })
})

describe('navItemsForRole and the portal', () => {
  it.each(['owner', 'admin', 'project_manager'])('puts Portal right after Tasks for %s', role => {
    expect(navItemsForRole(role, false).map(i => i.label).slice(0, 3)).toEqual(['Projects', 'Tasks', 'Portal'])
  })

  it('puts Portal first for a customer', () => {
    expect(navItemsForRole('customer', false)[0]).toMatchObject({ label: 'Portal', to: '/portal' })
  })

  it('gives a linguist no Portal', () => {
    expect(navItemsForRole('linguist', false).map(i => i.to)).not.toContain('/portal')
  })

  it('has no Portal in a vendor org', () => {
    expect(navItemsForRole('admin', false, true).map(i => i.label)).toEqual(['Projects', 'Tasks', 'Integrations', 'Dashboards', 'API'])
  })
})

describe('NavRail in a vendor org', () => {
  beforeEach(() => {
    localStorage.clear()
    readyCount.mockReset().mockResolvedValue(0)
    returnedCount.mockReset().mockResolvedValue(0)
  })

  const renderVendorRail = (role: string) => render(
    <MemoryRouter initialEntries={['/projects']}>
      <NavRail role={role} isPlatformAdmin={false} vendorOrg />
    </MemoryRouter>,
    { wrapper: withQueries },
  )

  it('links to Projects, Tasks, Integrations, Dashboards and API only', () => {
    renderVendorRail('admin')
    const nav = screen.getByRole('navigation')
    expect([...nav.querySelectorAll('a')].map(a => a.getAttribute('href'))).toEqual(['/projects', '/tasks', '/integrations', '/dashboards', '/api'])
  })

  it('links a linguist to Tasks and API only', () => {
    renderVendorRail('linguist')
    const nav = screen.getByRole('navigation')
    expect([...nav.querySelectorAll('a')].map(a => a.getAttribute('href'))).toEqual(['/tasks', '/api'])
  })

  it('counts the tasks ready to deliver on Tasks for a manager', async () => {
    readyCount.mockResolvedValue(3)
    renderVendorRail('project_manager')
    expect(await screen.findByTestId('nav-rail-count')).toHaveTextContent('3')
    expect(screen.getByRole('link', { name: /Tasks/ })).toContainElement(screen.getByTestId('nav-rail-count'))
  })

  it('counts the tasks the client sent back too, and says what waits', async () => {
    readyCount.mockResolvedValue(1)
    returnedCount.mockResolvedValue(2)
    renderVendorRail('admin')
    const count = await screen.findByTestId('nav-rail-count')
    await waitFor(() => expect(count).toHaveTextContent('3'))
    await expectTooltip(count, '3 to pass on or deliver')
  })

  it('shows a linguist no count and never asks for one', () => {
    readyCount.mockResolvedValue(3)
    renderVendorRail('linguist')
    expect(screen.queryByTestId('nav-rail-count')).toBeNull()
    expect(readyCount).not.toHaveBeenCalled()
  })
})

describe('NavRail', () => {
  beforeEach(() => localStorage.clear())

  it.each(['/projects', EDITOR_PATH])('collapses to an icon strip on %s, keeping every link', async path => {
    renderRail(path)
    const labelCount = navItemsForRole('admin', false).length
    expect(screen.getByTestId('nav-rail')).toHaveAttribute('data-collapsed', 'false')
    // Every nav row plus the wordmark.
    expect(screen.getAllByRole('link')).toHaveLength(labelCount + 1)

    await userEvent.click(screen.getByRole('button', { name: 'Collapse navigation' }))

    expect(screen.getByTestId('nav-rail')).toHaveAttribute('data-collapsed', 'true')
    // The visible labels are gone, but every route stays reachable AND named —
    // a collapsed row carries its label as `aria-label`.
    expect(screen.queryByText('Projects')).toBeNull()
    expect(screen.getAllByRole('link')).toHaveLength(labelCount)
    expect(screen.getByRole('link', { name: 'Projects' })).toHaveAttribute('href', '/projects')
    expect(localStorage.getItem('nav-rail-collapsed')).toBe('true')
  })

  it('reopens from the collapsed strip', async () => {
    localStorage.setItem('nav-rail-collapsed', 'true')
    renderRail('/projects')
    expect(screen.getByTestId('nav-rail')).toHaveAttribute('data-collapsed', 'true')

    await userEvent.click(screen.getByRole('button', { name: 'Expand navigation' }))
    expect(screen.getByTestId('nav-rail')).toHaveAttribute('data-collapsed', 'false')
    expect(screen.getByText('Projects')).toBeInTheDocument()
    expect(localStorage.getItem('nav-rail-collapsed')).toBe('false')
  })

  it('links the wordmark to the home page', () => {
    renderRail(EDITOR_PATH)
    expect(screen.getByRole('link', { name: 'OpenLoc' })).toHaveAttribute('href', '/')
  })

  it('keeps the wordmark and the toggle in one row, and shows only the toggle when collapsed', async () => {
    renderRail('/projects')
    const toggle = screen.getByTestId('nav-rail-toggle')
    const wordmark = screen.getByTestId('nav-rail-wordmark')
    expect(wordmark).toHaveTextContent('OpenLoc')
    expect(toggle.parentElement).toBe(wordmark.parentElement)

    await userEvent.click(toggle)
    expect(screen.queryByText('OpenLoc')).toBeNull()
    expect(screen.queryByRole('img', { name: 'OpenLoc' })).toBeNull()
    // The brand row now holds the expand control and nothing else.
    expect(screen.getByTestId('nav-rail-toggle').parentElement!.children).toHaveLength(1)
  })

  it('moves a collapsed row label into its tooltip', async () => {
    localStorage.setItem('nav-rail-collapsed', 'true')
    renderRail(EDITOR_PATH)
    const projects = screen.getByRole('link', { name: 'Projects' })
    // Nothing renders the label as text while collapsed…
    expect(screen.queryByText('Projects')).toBeNull()

    await userEvent.hover(projects)
    // …so the tooltip is what shows it to a sighted user. Finding it also
    // proves the Tooltip `render=` merge left the link intact.
    expect(await screen.findByText('Projects')).toBeInTheDocument()
    expect(projects).toHaveAttribute('href', '/projects')
  })

  it('marks the active route', () => {
    renderRail('/terminology')
    expect(screen.getByRole('link', { name: 'Terminology' })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByRole('link', { name: 'Projects' })).not.toHaveAttribute('aria-current')
  })
})

describe('NavRail on a phone-width screen', () => {
  beforeEach(() => {
    localStorage.clear()
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query === '(max-width: 767px)', media: query,
      addEventListener: () => {}, removeEventListener: () => {}, addListener: () => {}, removeListener: () => {},
    }))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('opens collapsed even when the saved choice is expanded, and never saves', async () => {
    localStorage.setItem('nav-rail-collapsed', 'false')
    renderRail('/projects')
    expect(screen.getByTestId('nav-rail')).toHaveAttribute('data-collapsed', 'true')

    await userEvent.click(screen.getByRole('button', { name: 'Expand navigation' }))
    expect(screen.getByTestId('nav-rail')).toHaveAttribute('data-collapsed', 'false')
    expect(localStorage.getItem('nav-rail-collapsed')).toBe('false')
  })

  it('collapses again after a page is picked', async () => {
    renderRail('/projects')
    await userEvent.click(screen.getByRole('button', { name: 'Expand navigation' }))
    await userEvent.click(screen.getByText('Terminology'))
    expect(screen.getByTestId('nav-rail')).toHaveAttribute('data-collapsed', 'true')
  })

  it('lies over the page when expanded, and a tap on the backdrop collapses it', async () => {
    renderRail('/projects')
    expect(screen.queryByTestId('nav-rail-backdrop')).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Expand navigation' }))
    expect(screen.getByTestId('nav-rail')).toHaveClass('fixed')

    await userEvent.click(screen.getByTestId('nav-rail-backdrop'))
    expect(screen.getByTestId('nav-rail')).toHaveAttribute('data-collapsed', 'true')
    expect(screen.queryByTestId('nav-rail-backdrop')).toBeNull()
  })
})
