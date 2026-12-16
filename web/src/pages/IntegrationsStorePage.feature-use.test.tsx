import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { toast } from 'sonner'
import IntegrationsStorePage from './IntegrationsStorePage'
import { formatDate } from '@/lib/datetime-format'
import { queryKeys } from '@/lib/query-keys'
import { TEST_STORE_CONNECTED as connected, TEST_STORE_REPORT as report } from '@/test/fixtures/app-store'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }))

const getMe = vi.fn()
const getAppStoreStatus = vi.fn()
const getAppStoreReport = vi.fn()
const getAppStoreFeatureUse = vi.fn()
const setAppStoreFeatureUse = vi.fn()
vi.mock('@/api', () => ({
  getMe: () => getMe(),
  getAppStoreStatus: () => getAppStoreStatus(),
  getAppStoreReport: () => getAppStoreReport(),
  getAppStoreFeatureUse: () => getAppStoreFeatureUse(),
  setAppStoreFeatureUse: (send: boolean) => setAppStoreFeatureUse(send),
  startAppStoreConnect: vi.fn(),
  disconnectAppStore: vi.fn(),
  syncAppStore: vi.fn(),
  ApiError: class ApiError extends Error { status: number; constructor(status: number, message: string) { super(message); this.status = status } },
}))
vi.mock('@/components/extensions/AllowedIntegrationsCard', () => ({
  AllowedIntegrationsCard: () => <div data-testid="allowed-integrations" />,
}))

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(<QueryClientProvider client={qc}><MemoryRouter><IntegrationsStorePage /></MemoryRouter></QueryClientProvider>)
  return Object.assign(userEvent.setup(), { qc })
}

const ownOrg = { ...report, organization_count: 1, organizations: [{ id: '11', name: 'Acme Legal', active_users: 2 }] }
const switchOf = (card: HTMLElement) => within(card).getByRole('switch', { name: 'Send feature use' })

beforeEach(() => {
  vi.clearAllMocks()
  getMe.mockResolvedValue({ role: 'owner', is_instance_admin: true, tenant_id: 11 })
  getAppStoreStatus.mockResolvedValue(connected)
  getAppStoreReport.mockResolvedValue(ownOrg)
  getAppStoreFeatureUse.mockResolvedValue({ send: true, shared: false })
})

describe('IntegrationsStorePage feature use', () => {
  it('gives an admin who is not the instance admin the switch, which turns feature use off for the organization', async () => {
    getMe.mockResolvedValue({ role: 'admin', is_instance_admin: false, tenant_id: 11 })
    getAppStoreFeatureUse.mockResolvedValueOnce({ send: true, shared: false }).mockResolvedValue({ send: false, shared: false })
    setAppStoreFeatureUse.mockResolvedValue(undefined)
    const user = renderPage()
    const card = await screen.findByTestId('app-store-feature-use')
    expect(screen.queryByTestId('app-store-connection')).not.toBeInTheDocument()
    expect(switchOf(card)).toBeChecked()
    await user.click(switchOf(card))
    await waitFor(() => expect(setAppStoreFeatureUse).toHaveBeenCalledWith(false))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('This organization no longer sends feature use.'))
    await waitFor(() => expect(getAppStoreFeatureUse).toHaveBeenCalledTimes(2))
    expect(switchOf(card)).not.toBeChecked()
    expect(getAppStoreStatus).not.toHaveBeenCalled()
  })

  it('says the organization sends feature use when it is turned on', async () => {
    getAppStoreFeatureUse.mockResolvedValue({ send: false, shared: false })
    setAppStoreFeatureUse.mockResolvedValue(undefined)
    const user = renderPage()
    await user.click(switchOf(await screen.findByTestId('app-store-feature-use')))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('This organization sends feature use.'))
  })

  it('gives a manager no switch and does not ask for the setting', async () => {
    getMe.mockResolvedValue({ role: 'project_manager', is_instance_admin: false, tenant_id: 11 })
    renderPage()
    // The page renders nothing until it knows who is signed in.
    expect(await screen.findByRole('heading', { name: 'OpenLoc Integration Store' })).toBeInTheDocument()
    expect(screen.queryByTestId('app-store-feature-use')).not.toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Send feature use' })).not.toBeInTheDocument()
    expect(getAppStoreFeatureUse).not.toHaveBeenCalled()
  })

  it('shows no switch on a server the Store shares', async () => {
    getMe.mockResolvedValue({ role: 'owner', is_instance_admin: false, tenant_id: 11 })
    getAppStoreFeatureUse.mockResolvedValue({ send: true, shared: true })
    const { qc } = renderPage()
    // The card renders nothing while the setting loads: wait for its answer.
    await waitFor(() => expect(qc.getQueryState(queryKeys.appStore.featureUse)?.status).toBe('success'))
    expect(screen.queryByTestId('app-store-feature-use')).not.toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Send feature use' })).not.toBeInTheDocument()
  })

  it('shows the feature use and first steps of the organization signed in to only, with labels, UTC days and totals', async () => {
    getAppStoreFeatureUse.mockResolvedValue({ send: true, shared: true })
    getAppStoreReport.mockResolvedValue({
      ...report,
      organization_count: 2,
      organizations: [
        { id: '11', name: 'Acme Legal', active_users: 3, feature_uses: { mcp: 2, editor: 1500 },
          first_steps: { project: '2026-11-02', file: '2026-11-03', confirmed_segment: '2026-11-04', ai_key: '2026-11-20', invite: '2026-11-21' },
          total: { projects: 1200, files: 34 }, steps_total: { confirmed_segments: 41, ai_keys: 2, invites: 5 } },
        { id: '12', name: 'Acme Labs', active_users: 9, feature_uses: { tm: 4 }, first_steps: { project: '2026-10-01' } },
      ],
    })
    renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(await within(sent).findByText(`Feature use on ${formatDate('2026-11-29', { timeZone: 'UTC' })}`)).toBeInTheDocument()
    const uses = within(sent).getByTestId('app-store-feature-use-11')
    expect(uses).toHaveTextContent(`3Editor ${(1500).toLocaleString()}, MCP 2`)
    expect(uses).not.toHaveTextContent('Acme Legal')
    // Another organization's feature use is not shown here, though the report lists it.
    expect(within(sent).queryByTestId('app-store-feature-use-12')).not.toBeInTheDocument()
    expect(within(sent).queryByTestId('app-store-first-steps-12')).not.toBeInTheDocument()
    expect(within(sent).getByTestId('app-store-organization-12')).toBeInTheDocument()
    const steps = within(sent).getByTestId('app-store-first-steps-11')
    // Each step shows its first day and the total.
    for (const [day, total] of [['2026-11-02', (1200).toLocaleString()], ['2026-11-03', '34'], ['2026-11-04', '41'], ['2026-11-20', '2'], ['2026-11-21', '5']]) {
      expect(within(steps).getByText(`${formatDate(day, { timeZone: 'UTC' })} · ${total}`)).toBeInTheDocument()
    }
    expect(within(steps).queryByText('—')).not.toBeInTheDocument()
  })

  it('shows a dash for a step not taken, whatever its count', async () => {
    getAppStoreReport.mockResolvedValue({ ...report, organization_count: 1, organizations: [
      { id: '11', name: 'Acme Legal', first_steps: { project: '2026-11-02' }, total: { projects: 3, files: 2 }, steps_total: { invites: 4 } },
    ] })
    renderPage()
    const steps = await screen.findByTestId('app-store-first-steps-11')
    expect(within(steps).getByText(`${formatDate('2026-11-02', { timeZone: 'UTC' })} · 3`)).toBeInTheDocument()
    expect(within(steps).getAllByText('—')).toHaveLength(4)
  })

  it('hides the feature use tables at the click and shows the switch saving until the server answers', async () => {
    let answer!: () => void
    setAppStoreFeatureUse.mockReturnValue(new Promise<void>(resolve => { answer = resolve }))
    getAppStoreFeatureUse.mockResolvedValueOnce({ send: true, shared: false }).mockResolvedValue({ send: false, shared: false })
    const user = renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(await within(sent).findByText(/Feature use on/)).toBeInTheDocument()
    const card = screen.getByTestId('app-store-feature-use')
    await user.click(switchOf(card))
    expect(switchOf(card)).not.toBeChecked()
    expect(switchOf(card)).toHaveAttribute('aria-busy', 'true')
    expect(within(card).getByTestId('app-store-feature-use-switch-loading')).toBeInTheDocument()
    expect(within(sent).queryByText(/Feature use on/)).not.toBeInTheDocument()
    expect(within(sent).queryByText('First steps')).not.toBeInTheDocument()
    answer()
    await waitFor(() => expect(switchOf(card)).not.toHaveAttribute('aria-busy'))
    expect(switchOf(card)).not.toBeChecked()
    await waitFor(() => expect(getAppStoreReport).toHaveBeenCalledTimes(2))
  })

  it('puts the switch and the tables back when turning feature use off fails', async () => {
    setAppStoreFeatureUse.mockRejectedValue(new Error('database gone'))
    const user = renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(await within(sent).findByText(/Feature use on/)).toBeInTheDocument()
    const card = screen.getByTestId('app-store-feature-use')
    await user.click(switchOf(card))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('Could not change feature use: database gone'))
    expect(switchOf(card)).toBeChecked()
    expect(switchOf(card)).not.toHaveAttribute('aria-busy')
    expect(within(sent).getByText(/Feature use on/)).toBeInTheDocument()
  })

  it('shows no feature use tables for an organization that does not send it', async () => {
    getAppStoreFeatureUse.mockResolvedValue({ send: false, shared: false })
    getAppStoreReport.mockResolvedValue({ ...report, organization_count: 1, organizations: [{ id: '11', name: 'Acme Legal', total: { users: 4 } }] })
    renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(await within(sent).findByTestId('app-store-organization-11')).toBeInTheDocument()
    await screen.findByTestId('app-store-feature-use')
    expect(within(sent).queryByText(/Feature use on/)).not.toBeInTheDocument()
    expect(within(sent).queryByText('First steps')).not.toBeInTheDocument()
  })

  it('shows a platform admin who is a linguist in the organization its feature use, without asking for the setting', async () => {
    getMe.mockResolvedValue({ role: 'linguist', is_instance_admin: true, tenant_id: 11 })
    renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(await within(sent).findByTestId('app-store-feature-use-11')).toBeInTheDocument()
    expect(screen.queryByTestId('app-store-feature-use')).not.toBeInTheDocument()
    expect(getAppStoreFeatureUse).not.toHaveBeenCalled()
  })

  it('shows a platform admin no feature use tables when the report carries none for the organization', async () => {
    getMe.mockResolvedValue({ role: 'linguist', is_instance_admin: true, tenant_id: 11 })
    getAppStoreReport.mockResolvedValue({ ...report, organization_count: 1, organizations: [{ id: '11', name: 'Acme Legal', total: { users: 4 } }] })
    renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(await within(sent).findByTestId('app-store-organization-11')).toBeInTheDocument()
    expect(within(sent).queryByText(/Feature use on/)).not.toBeInTheDocument()
    expect(within(sent).queryByText('First steps')).not.toBeInTheDocument()
  })
})
