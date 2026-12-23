// Pins who finds Logs in the account menu: managers and up, only when the
// server keeps a log, never in a vendor org.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { setPortalHost } from '@/lib/portal-host'
import { queryKeys } from '@/lib/query-keys'
import { UserMenu } from './UserMenu'

const getMe = vi.fn()
let config: { llm_log: boolean; issues: boolean; issues_team?: boolean } = { llm_log: true, issues: false }
const orgApi = vi.hoisted(() => ({ listOrgs: vi.fn(), selectOrg: vi.fn(), selectTestOrg: vi.fn() }))
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => getMe(),
  logout: vi.fn(),
  listOrgs: () => orgApi.listOrgs(),
  selectOrg: (id: number) => orgApi.selectOrg(id),
  selectTestOrg: (id: number) => orgApi.selectTestOrg(id),
}))
vi.mock('@/pages/docs/DocsHost', () => ({ useAppConfig: () => ({ data: config }), siteLink: (_: unknown, p: string) => p }))
let tours: { name: string }[] = []
vi.mock('@/lib/playbooks', () => ({ useStartSavedTour: () => ({ tours }) }))
vi.mock('@/components/issues/ReportIssueDialog', () => ({ ReportIssueDialog: () => null }))
const getStarted = vi.hoisted(() => ({ getGetStarted: vi.fn(), setGetStartedHidden: vi.fn(), skipGetStartedMCP: vi.fn(), skipGetStartedStep: vi.fn() }))
vi.mock('@/api/get-started', () => getStarted)

// Waits for /me (the trigger carries the name) so the menu is checked with the
// org kind loaded.
// `orgs` seeds the org list, so the menu's first render already has it.
async function openMenu(role: string, orgs?: unknown[]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  if (orgs) qc.setQueryData(queryKeys.auth.orgs, orgs)
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <UserMenu role={role} />
        <Routes>
          <Route path="/about" element={<p>About page</p>} />
          <Route path="/projects" element={<p>Projects page</p>} />
          <Route path="/start" element={<p>Start page</p>} />
          <Route path="/logs" element={<p>Logs page</p>} />
          <Route path="/issues" element={<p>Member issues page</p>} />
          <Route path="/platform/issues" element={<p>Team issues page</p>} />
          <Route path="*" element={null} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  await userEvent.click(await screen.findByRole('button', { name: 'Ann — account menu' }))
  return qc
}

beforeEach(() => {
  vi.clearAllMocks()
  getMe.mockReset().mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer' })
  config = { llm_log: true, issues: false }
  tours = []
  orgApi.listOrgs.mockReset().mockResolvedValue([])
  orgApi.selectOrg.mockReset().mockReturnValue(new Promise(() => {}))
  orgApi.selectTestOrg.mockReset().mockReturnValue(new Promise(() => {}))
})

describe('UserMenu — Logs', () => {
  it.each(['owner', 'admin', 'project_manager'])('shows it to a %s when the server keeps a log', async role => {
    await openMenu(role)
    expect(await screen.findByTestId('user-menu-llm-calls')).toHaveTextContent(/^Logs$/)
    await userEvent.click(screen.getByTestId('user-menu-llm-calls'))
    expect(await screen.findByText('Logs page')).toBeInTheDocument()
  })

  it('hides it from a linguist', async () => {
    await openMenu('linguist')
    await screen.findByTestId('user-menu-mcp-settings')
    expect(screen.queryByTestId('user-menu-llm-calls')).toBeNull()
  })

  it('hides it when the server keeps no log', async () => {
    config = { llm_log: false, issues: false }
    await openMenu('admin')
    await screen.findByTestId('user-menu-mcp-settings')
    expect(screen.queryByTestId('user-menu-llm-calls')).toBeNull()
  })

  it('hides it in a vendor org', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'vendor' })
    await openMenu('admin')
    await screen.findByText('Settings')
    expect(screen.queryByTestId('user-menu-llm-calls')).toBeNull()
  })
})

describe('UserMenu — Store settings', () => {
  it('shows it to an instance admin whatever their org role', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer', is_instance_admin: true })
    await openMenu('project_manager')
    expect(await screen.findByTestId('user-menu-integrations-store')).toHaveTextContent('Store settings')
  })

  // A customer's portal has no store page, even for a platform admin.
  it('hides it from a customer who is the instance admin', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer', is_instance_admin: true })
    await openMenu('customer')
    await screen.findByText('Settings')
    expect(screen.queryByTestId('user-menu-integrations-store')).toBeNull()
  })

  it.each(['owner', 'admin'])('shows it to an org %s for the allowed integrations', async role => {
    await openMenu(role)
    expect(await screen.findByTestId('user-menu-integrations-store')).toBeInTheDocument()
  })

  it.each(['project_manager', 'linguist'])('hides it from a %s who is not the instance admin', async role => {
    await openMenu(role)
    await screen.findByTestId('user-menu-mcp-settings')
    expect(screen.queryByTestId('user-menu-integrations-store')).toBeNull()
  })

  // A vendor org has no store page: the link would send its admin home.
  it('hides it from a vendor org admin', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'vendor' })
    await openMenu('admin')
    await screen.findByTestId('user-menu-mcp-settings')
    expect(screen.queryByTestId('user-menu-integrations-store')).toBeNull()
  })
})

describe('UserMenu — the pages of the team’s app', () => {
  afterEach(() => setPortalHost(false))

  // The same person sees every one of these pages in the app's menu.
  it.each([
    ['the app’s host', false, ['Organization settings', 'Store settings', 'Logs', 'Start', 'Learn'], 'Team issues page'],
    ['the Portal’s own host', true, [], 'Member issues page'],
  ])('leads a platform admin to these pages of the team’s app on %s', async (_, portalHost, teamItems, issuesPage) => {
    setPortalHost(portalHost)
    config = { llm_log: true, issues: true, issues_team: true }
    tours = [{ name: 'first-project' }]
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer', role: 'owner', is_instance_admin: true, is_platform_admin: true })
    const guide = Promise.resolve({
      audience: 'admin', hidden: false, mcp_connected: false, assistant_ready: false, trial_ai_credit: false, has_project: false,
      steps: [{ id: 'ai', state: 'todo' }],
    })
    getStarted.getGetStarted.mockReturnValue(guide)
    await openMenu('owner')
    await screen.findByTestId('user-menu-reported-issues')
    await act(async () => { await guide })
    const items = screen.getAllByRole('menuitem').map(i => i.textContent)
    const everywhere = ['Settings', 'MCP settings', 'Docs', 'Developers', 'About', 'Report an issue', 'Reported issues', 'Sign out']
    expect(items.filter(i => !everywhere.includes(i ?? ''))).toEqual(teamItems)
    expect(items).toEqual(expect.arrayContaining(everywhere))
    await userEvent.click(screen.getByTestId('user-menu-reported-issues'))
    expect(await screen.findByText(issuesPage)).toBeInTheDocument()
  })
})

// The access keys are on the API page in the left nav; the menu's
// Developers item opens the developer docs.
describe('UserMenu — Developers', () => {
  it.each(['admin', 'linguist', 'customer'])('offers a %s Developers and no Access keys', async role => {
    await openMenu(role)
    expect(await screen.findByTestId('user-menu-developers')).toHaveTextContent('Developers')
    expect(screen.queryByRole('menuitem', { name: /access keys/i })).toBeNull()
    expect(screen.queryByRole('menuitem', { name: /^API$/ })).toBeNull()
  })
})

// MCP settings: connecting an AI tool. Every role, a customer and a vendor
// org's members included.
describe('UserMenu — MCP settings', () => {
  it.each([['customer', 'linguist'], ['customer', 'customer'], ['vendor', 'linguist'], ['vendor', 'admin']])(
    'shows it in a %s org to a %s', async (kind, role) => {
      getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: kind })
      await openMenu(role)
      expect(await screen.findByTestId('user-menu-mcp-settings')).toHaveTextContent('MCP settings')
    })
})

describe('UserMenu — issue reports', () => {
  it('offers them to a member when the server reaches the tracker', async () => {
    config = { llm_log: false, issues: true }
    await openMenu('linguist')
    expect(await screen.findByTestId('user-menu-report-issue')).toBeInTheDocument()
    expect(screen.getByTestId('user-menu-reported-issues')).toBeInTheDocument()
  })

  // Reported issues opens the support team's view only for a platform admin
  // of a server that offers it; anyone else gets their org's issues.
  // The team's page is in the main app only: in a vendor org or the requester
  // portal a platform admin gets their own issues, as anyone there does.
  it.each([
    ['a platform admin of a server that offers the team’s view', true, true, 'customer', 'owner', 'Team issues page'],
    ['a platform admin of any other server', true, false, 'customer', 'owner', 'Member issues page'],
    ['a member of a server that offers the team’s view', false, true, 'customer', 'owner', 'Member issues page'],
    ['a platform admin in a vendor org', true, true, 'vendor', 'owner', 'Member issues page'],
    ['a platform admin who is a requester', true, true, 'customer', 'requester', 'Member issues page'],
  ])('opens the right page for %s', async (_, admin, teamView, kind, role, page) => {
    config = { llm_log: false, issues: true, issues_team: teamView }
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: kind, is_platform_admin: admin })
    await openMenu(role)
    await userEvent.click(await screen.findByTestId('user-menu-reported-issues'))
    expect(await screen.findByText(page)).toBeInTheDocument()
  })

  it('hides them from a platform operator viewing the org', async () => {
    config = { llm_log: false, issues: true }
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer', impersonating: true })
    await openMenu('owner')
    await screen.findByText('Settings')
    expect(screen.queryByTestId('user-menu-report-issue')).toBeNull()
    expect(screen.queryByTestId('user-menu-reported-issues')).toBeNull()
  })
})

// About is for everyone: every role, and vendor orgs too.
describe('UserMenu — About', () => {
  it.each(['owner', 'project_manager', 'linguist', 'requester'])('takes a %s to the About page', async role => {
    await openMenu(role)
    await userEvent.click(await screen.findByTestId('user-menu-about'))
    expect(await screen.findByText('About page')).toBeInTheDocument()
  })

  it('shows it in a vendor org', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'vendor' })
    await openMenu('admin')
    expect(await screen.findByTestId('user-menu-about')).toHaveTextContent('About')
  })
})

describe('UserMenu — Start', () => {
  const left = (hidden: boolean) => ({
    audience: 'admin', hidden, mcp_connected: false, assistant_ready: false, trial_ai_credit: false, has_project: false,
    steps: [{ id: 'ai', state: 'done', detail: 'claude' }, { id: 'integrations', state: 'todo' }],
  })

  it('brings a hidden guide back and opens the Start page', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer', role: 'admin' })
    getStarted.getGetStarted.mockResolvedValue(left(true))
    getStarted.setGetStartedHidden.mockResolvedValue(left(false))
    await openMenu('admin')
    await userEvent.click(await screen.findByTestId('user-menu-get-started'))
    expect(getStarted.setGetStartedHidden).toHaveBeenCalledWith(false, expect.anything())
    expect(await screen.findByText('Start page')).toBeInTheDocument()
  })

  it('is there for the first project: every step done, the assistant works and no project yet', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer', role: 'admin' })
    getStarted.getGetStarted.mockResolvedValue({ ...left(false), assistant_ready: true, steps: [{ id: 'ai', state: 'done', detail: 'claude' }] })
    await openMenu('admin')
    expect(await screen.findByTestId('user-menu-get-started')).toBeInTheDocument()
  })

  it('stays once every step is done and the organization has a project, and opening it changes nothing', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer', role: 'admin' })
    getStarted.getGetStarted.mockResolvedValue({ ...left(true), assistant_ready: true, has_project: true, steps: [{ id: 'ai', state: 'done', detail: 'claude' }] })
    await openMenu('admin')
    const item = await screen.findByTestId('user-menu-get-started')
    expect(item).toHaveTextContent(/^Start$/)
    await userEvent.click(item)
    expect(await screen.findByText('Start page')).toBeInTheDocument()
    expect(getStarted.setGetStartedHidden).not.toHaveBeenCalled()
  })

  it('is not there for a linguist, who is not asked', async () => {
    getMe.mockResolvedValue({ name: 'Ann', email: 'test@test.com', tenant_kind: 'customer', role: 'linguist' })
    await openMenu('linguist')
    await screen.findByTestId('user-menu-mcp-settings')
    expect(getStarted.getGetStarted).not.toHaveBeenCalled()
    expect(screen.queryByTestId('user-menu-get-started')).toBeNull()
  })
})

// An org with a test organization: the org and its test organization are one
// pick-one list under the email, for every member.
describe('UserMenu — test organization', () => {
  const acme = { tenant_id: 1, tenant_name: 'Acme', role: 'member', tenant_kind: 'customer' }
  const rows = async () => ({
    org: await screen.findByRole('menuitemradio', { name: 'Acme' }),
    test: await screen.findByRole('menuitemradio', { name: 'Acme test' }),
  })

  it('ticks the org, and picking the test org opens it, once while the request is open', async () => {
    getMe.mockResolvedValue({ name: 'Ann', tenant_id: 1, tenant_name: 'Acme', tenant_kind: 'customer' })
    orgApi.listOrgs.mockResolvedValue([acme])
    await openMenu('linguist')
    const { org, test } = await rows()
    expect(org).toHaveAttribute('aria-checked', 'true')
    expect(test).toHaveAttribute('aria-checked', 'false')
    await userEvent.click(org)
    expect(orgApi.selectOrg).not.toHaveBeenCalled()
    await userEvent.click(test)
    await waitFor(() => expect(orgApi.selectTestOrg).toHaveBeenCalledWith(1))
    await userEvent.click(test)
    expect(orgApi.selectTestOrg).toHaveBeenCalledTimes(1)
    expect(orgApi.selectOrg).not.toHaveBeenCalled()
  })

  it('lets the test org be opened again after a failed open', async () => {
    getMe.mockResolvedValue({ name: 'Ann', tenant_id: 1, tenant_name: 'Acme', tenant_kind: 'customer' })
    orgApi.listOrgs.mockResolvedValue([acme])
    orgApi.selectTestOrg.mockRejectedValueOnce(new Error('offline'))
    await openMenu('linguist')
    const { test } = await rows()
    await userEvent.click(test)
    await waitFor(() => expect(orgApi.selectTestOrg).toHaveBeenCalledTimes(1))
    await userEvent.click(test)
    await waitFor(() => expect(orgApi.selectTestOrg).toHaveBeenCalledTimes(2))
  })

  it('ticks the test org inside it, and picking the org goes back', async () => {
    getMe.mockResolvedValue({ name: 'Ann', tenant_id: 7, tenant_name: 'Acme', tenant_kind: 'customer', test_of: 1 })
    orgApi.listOrgs.mockResolvedValue([acme])
    await openMenu('admin')
    const { org, test } = await rows()
    expect(test).toHaveAttribute('aria-checked', 'true')
    expect(org).toHaveAttribute('aria-checked', 'false')
    await userEvent.click(test)
    expect(orgApi.selectOrg).not.toHaveBeenCalled()
    await userEvent.click(org)
    await waitFor(() => expect(orgApi.selectOrg).toHaveBeenCalledWith(1))
    expect(orgApi.selectTestOrg).not.toHaveBeenCalled()
  })

  it.each([
    ['a vendor org', { ...acme, tenant_kind: 'vendor' }, {}],
    ['a disabled org', { ...acme, disabled_at: '2026-01-01T00:00:00Z' }, {}],
    ['the Playground', acme, { demo: true }],
  ])('shows the org as a plain line, with no choice, in %s', async (_, org, meExtra) => {
    getMe.mockResolvedValue({ name: 'Ann', tenant_id: 1, tenant_name: 'Acme', tenant_kind: org.tenant_kind, ...meExtra })
    orgApi.listOrgs.mockResolvedValue([org])
    await openMenu('admin', [org])
    await screen.findByRole('menuitem', { name: /about/i })
    expect(screen.queryAllByRole('menuitemradio')).toHaveLength(0)
    expect(screen.getByText('Acme')).toBeInTheDocument()
  })
})
