import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { toast } from 'sonner'
import IntegrationsStorePage, { STORE_NOT_TOLD } from './IntegrationsStorePage'
import AppStoreComingSoonPage, { APP_STORE_COMING_SOON_PATH } from './AppStoreComingSoonPage'
import { chipVariants, type ChipColor } from '@/components/ui/chip'
import { formatDate } from '@/lib/datetime-format'
import { endTrip, startTrip } from '@/lib/get-started'
import { queryKeys } from '@/lib/query-keys'
import { TEST_STORE_CONNECTED, TEST_STORE_NOTICE, TEST_STORE_NOT_CONNECTED, TEST_STORE_REPORT } from '@/test/fixtures/app-store'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }))

const getMe = vi.fn()
const getAppStoreStatus = vi.fn()
const getAppStoreReport = vi.fn()
const startAppStoreConnect = vi.fn()
const disconnectAppStore = vi.fn()
const syncAppStore = vi.fn()
const getAppStoreFeatureUse = vi.fn()
const setAppStoreFeatureUse = vi.fn()
vi.mock('@/api', () => ({
  getMe: () => getMe(),
  getAppStoreStatus: () => getAppStoreStatus(),
  getAppStoreReport: () => getAppStoreReport(),
  startAppStoreConnect: () => startAppStoreConnect(),
  disconnectAppStore: () => disconnectAppStore(),
  syncAppStore: () => syncAppStore(),
  getAppStoreFeatureUse: () => getAppStoreFeatureUse(),
  setAppStoreFeatureUse: (send: boolean) => setAppStoreFeatureUse(send),
  ApiError: class ApiError extends Error { status: number; constructor(status: number, message: string) { super(message); this.status = status } },
}))
// The card has its own tests; here only whether the page shows it.
vi.mock('@/components/extensions/AllowedIntegrationsCard', () => ({
  AllowedIntegrationsCard: () => <div data-testid="allowed-integrations" />,
}))

const NOTICE = TEST_STORE_NOTICE
const report = TEST_STORE_REPORT
const notConnected = TEST_STORE_NOT_CONNECTED
const connected = TEST_STORE_CONNECTED

function expectChipColor(chip: HTMLElement, color: ChipColor) {
  for (const cls of chipVariants({ color }).split(' ')) expect(chip).toHaveClass(cls)
}

function renderPage(path = '/integrations-store', qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })) {
  render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[path]}><IntegrationsStorePage /></MemoryRouter></QueryClientProvider>)
  return userEvent.setup()
}

const assign = vi.fn()
beforeEach(() => {
  vi.clearAllMocks()
  getMe.mockResolvedValue({ role: 'owner', is_instance_admin: true, tenant_id: 11, email: 'owner@acme.example' })
  getAppStoreReport.mockResolvedValue(report)
  getAppStoreFeatureUse.mockResolvedValue({ send: true, shared: false })
  vi.stubGlobal('location', { ...window.location, assign })
})
afterEach(() => { vi.unstubAllGlobals() })

describe('IntegrationsStorePage', () => {
  it('shows an org owner who is not the instance admin no store connection', async () => {
    getMe.mockResolvedValue({ role: 'owner', is_instance_admin: false })
    renderPage()
    expect(await screen.findByTestId('allowed-integrations')).toBeInTheDocument()
    expect(screen.queryByTestId('app-store-connection')).not.toBeInTheDocument()
    expect(getAppStoreStatus).not.toHaveBeenCalled()
  })

  it('shows an instance admin who is not an org admin only the store connection', async () => {
    getMe.mockResolvedValue({ role: 'project_manager', is_instance_admin: true })
    getAppStoreStatus.mockResolvedValue(notConnected)
    renderPage()
    expect(await screen.findByTestId('app-store-connection')).toBeInTheDocument()
    expect(screen.queryByTestId('allowed-integrations')).not.toBeInTheDocument()
  })

  it('shows what the server would send before connecting, and opens the store on Connect', async () => {
    getAppStoreStatus.mockResolvedValue(notConnected)
    startAppStoreConnect.mockResolvedValue({ redirect_url: 'https://store.example.com/connect?state=x' })
    const user = renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(within(await within(sent).findByTestId('app-store-security')).getByText('github 1.0.0')).toBeInTheDocument()
    expect(within(sent).getByTestId('app-store-usage-users')).toHaveTextContent('3')
    expect(within(sent).getAllByRole('heading', { level: 4 }).map(h => h.textContent)).toEqual([
      'To count new human words', 'To count processed words', 'To check the license', 'For security', 'On size, against abuse',
    ])
    expect(within(sent).getByText(
      'After you connect, once a day, exactly this: numbers and organization names. Never user email addresses or their domains, never file names, never translation content.',
    )).toBeInTheDocument()
    expect(screen.getByTestId('app-store-state')).toHaveTextContent('Not connected')
    // Nothing to warn about, and no notice before a connection.
    expect(screen.queryByTestId('app-store-warning')).not.toBeInTheDocument()
    expect(screen.queryByTestId('app-store-notice')).not.toBeInTheDocument()
    // The Store connects only a Store account with the same email as this login.
    expect(screen.getByTestId('app-store-same-email')).toHaveTextContent(
      'Sign in to the Store with owner@acme.example, your OpenLoc login. The Store accepts work emails only.',
    )

    await user.click(screen.getByTestId('app-store-connect'))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://store.example.com/connect?state=x'))
  })

  it('opens the coming soon page instead of the store while the store is not up', async () => {
    getAppStoreStatus.mockResolvedValue(notConnected)
    startAppStoreConnect.mockResolvedValue({ coming_soon: true })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/integrations-store']}>
          <Routes>
            <Route path="/integrations-store" element={<IntegrationsStorePage />} />
            <Route path={APP_STORE_COMING_SOON_PATH} element={<AppStoreComingSoonPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    await user.click(await screen.findByTestId('app-store-connect'))
    expect(await screen.findByTestId('app-store-coming-soon')).toHaveTextContent('The Store is coming soon')
    expect(assign).not.toHaveBeenCalled()

    await user.click(screen.getByRole('link', { name: 'OpenLoc Integration Store' }))
    expect(await screen.findByTestId('app-store-connect')).toBeInTheDocument()
  })

  it('shows a connection with its plan label and disconnects after confirming', async () => {
    getAppStoreStatus.mockResolvedValue(connected)
    disconnectAppStore.mockResolvedValue({ store_told: true })
    const user = renderPage()
    expect(await screen.findByText('Own content (free)')).toBeInTheDocument()
    expect(screen.queryByText('own_content')).not.toBeInTheDocument()
    expect(screen.getByTestId('app-store-state')).toHaveTextContent('Connected')

    await user.click(screen.getByTestId('app-store-disconnect'))
    expect(disconnectAppStore).not.toHaveBeenCalled()
    expect(await screen.findByText(/Integrations added from the Store stop working at once/)).toBeInTheDocument()
    expect(screen.getByText(/Connect again with the same Store account, at this server's address, to keep your plan/)).toBeInTheDocument()
    await user.click(await screen.findByTestId('app-store-disconnect-confirm'))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Disconnected from the Store.'))
    expect(toast.warning).not.toHaveBeenCalled()
  })

  it('says what the next connect asks for when the Store could not be told of the disconnect', async () => {
    getAppStoreStatus.mockResolvedValue(connected)
    disconnectAppStore.mockResolvedValue({ store_told: false })
    const user = renderPage()
    await user.click(await screen.findByTestId('app-store-disconnect'))
    await user.click(await screen.findByTestId('app-store-disconnect-confirm'))
    await waitFor(() => expect(toast.warning).toHaveBeenCalledWith(STORE_NOT_TOLD))
    expect(toast.success).not.toHaveBeenCalled()
  })

  it('syncs now and shows what the Store answered', async () => {
    const marked = { ...connected, managed: true, plan: 'hosted' }
    getAppStoreStatus.mockResolvedValueOnce(connected).mockResolvedValue(marked)
    syncAppStore.mockResolvedValue(marked)
    const user = renderPage()
    await user.click(await screen.findByTestId('app-store-sync'))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Synced with the Store.'))
    expect(await screen.findByText('Hosted by OpenLoc')).toBeInTheDocument()
    expect(screen.queryByTestId('app-store-disconnect')).not.toBeInTheDocument()
  })

  it('says so when the sync fails or the Store refuses the report', async () => {
    getAppStoreStatus.mockResolvedValue(connected)
    syncAppStore.mockRejectedValueOnce(new Error('The sync with the Store failed. Try again later.'))
    const user = renderPage()
    await user.click(await screen.findByTestId('app-store-sync'))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('The sync with the Store failed. Try again later.'))

    syncAppStore.mockResolvedValueOnce({ ...connected, last_error: 'The key is not valid.' })
    await user.click(screen.getByTestId('app-store-sync'))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('The Store refused the report: The key is not valid.'))

    const line = "This server's use of OpenLoc is not licensed. Its Store access was revoked."
    syncAppStore.mockResolvedValueOnce({ ...connected, state: 'revoked', warn: true, line })
    await user.click(screen.getByTestId('app-store-sync'))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(line))
    expect(toast.success).not.toHaveBeenCalled()
  })

  it('offers no sync before the server is connected', async () => {
    getAppStoreStatus.mockResolvedValue(notConnected)
    renderPage()
    expect(await screen.findByTestId('app-store-connect')).toBeInTheDocument()
    expect(screen.queryByTestId('app-store-sync')).not.toBeInTheDocument()
  })

  it('shows the store refusal of the last report', async () => {
    getAppStoreStatus.mockResolvedValue({ ...connected, last_error: 'The Store access of this instance was revoked. Contact OpenLoc.' })
    renderPage()
    expect(await screen.findByRole('alert')).toHaveTextContent('was revoked')
  })

  it('offers no connect or disconnect on a server whose access comes from its deployment', async () => {
    getAppStoreStatus.mockResolvedValue({ ...connected, managed: true, plan: 'hosted' })
    renderPage()
    expect(await screen.findByText('Hosted by OpenLoc')).toBeInTheDocument()
    expect(screen.queryByTestId('app-store-disconnect')).not.toBeInTheDocument()
    expect(screen.queryByTestId('app-store-connect')).not.toBeInTheDocument()
    expect(screen.getByTestId('app-store-sync')).toBeInTheDocument()
  })

  it('shows a trial with its line, the store reason, its end and the license notice', async () => {
    getAppStoreStatus.mockResolvedValue({
      ...connected, plan: 'trial', state: 'trial', warn: true,
      line: 'Trial, 5 days left. Talk to us for a license.', reason: 'Your trial ends soon.',
      access_ends_at: '2026-12-04T10:00:00Z',
    })
    renderPage()
    const chip = await screen.findByTestId('app-store-state')
    expect(chip).toHaveTextContent('Trial')
    expectChipColor(chip, 'yellow')
    const warning = screen.getByTestId('app-store-warning')
    expect(warning).toHaveTextContent('Trial, 5 days left. Talk to us for a license.')
    expect(warning).toHaveTextContent('Your trial ends soon.')
    expect(screen.getByText('Access ends')).toBeInTheDocument()
    expect(screen.queryByText('License ends')).not.toBeInTheDocument()
    expect(screen.getByTestId('app-store-notice')).toHaveTextContent(NOTICE)
  })

  it.each([
    ['expired', 'Expired', 'red'],
    ['revoked', 'Revoked', 'red'],
    ['key_ran_out', 'Key ran out', 'yellow'],
    ['paused', 'paused', 'grey'],
  ] as const)('shows the %s state as a chip with its line', async (state, label, color) => {
    getAppStoreStatus.mockResolvedValue({ ...connected, state, warn: true, line: `The line for ${state}.` })
    renderPage()
    const chip = await screen.findByTestId('app-store-state')
    expect(chip).toHaveTextContent(label)
    expectChipColor(chip, color)
    expect(screen.getByTestId('app-store-warning')).toHaveTextContent(`The line for ${state}.`)
  })

  it('shows the state of a hosted server the store refused before its first report', async () => {
    getAppStoreStatus.mockResolvedValue({
      ...notConnected, managed: true, state: 'revoked', warn: true,
      line: "This server's use of OpenLoc is not licensed. Its Store access was revoked.",
    })
    renderPage()
    const chip = await screen.findByTestId('app-store-state')
    expect(chip).toHaveTextContent('Revoked')
    expectChipColor(chip, 'red')
    expect(screen.getByTestId('app-store-warning')).toHaveTextContent('was revoked')
    // A hosted server has no Connect, so no sign-in line either.
    expect(screen.queryByTestId('app-store-same-email')).not.toBeInTheDocument()
  })

  it('shows no warning for an active connection, and a plan it does not know as its text', async () => {
    getAppStoreStatus.mockResolvedValue({ ...connected, plan: 'partner', license_ends_at: '2027-11-09T10:00:00Z' })
    renderPage()
    expect(await screen.findByText('partner')).toBeInTheDocument()
    expectChipColor(screen.getByTestId('app-store-state'), 'green')
    expect(screen.getByText('License ends')).toBeInTheDocument()
    expect(screen.getByText('Since')).toBeInTheDocument()
    expect(screen.queryByTestId('app-store-warning')).not.toBeInTheDocument()
  })

  it('shows the report numbers, total and last day, and how many organizations are not listed', async () => {
    getAppStoreStatus.mockResolvedValue(connected)
    getAppStoreReport.mockResolvedValue({
      ...report,
      total: { new_human_words: 1234567, mt_words: 50, users: 9 },
      last_day: { new_human_words: 300 },
      organization_count: 7,
      organizations: [
        { id: '11', name: 'Acme Legal', total: { users: 4 } },
        { id: '12', name: 'Acme Labs' },
      ],
    })
    renderPage()
    const sent = await screen.findByTestId('app-store-report')
    const words = await within(sent).findByTestId('app-store-usage-new_human_words')
    expect(within(words).getByText('New human words')).toBeInTheDocument()
    expect(within(words).getByText((1234567).toLocaleString())).toBeInTheDocument()
    expect(within(words).getByText('300')).toBeInTheDocument()
    // A number the server left out is 0.
    const exact = within(sent).getByTestId('app-store-usage-words_exact')
    expect(within(exact).getAllByText('0')).toHaveLength(2)
    expect(within(sent).getByTestId('app-store-organization-11')).toHaveTextContent('Acme Legal4')
    expect(within(sent).getByTestId('app-store-organization-12')).toHaveTextContent('Acme Labs0')
    expect(within(sent).getByTestId('app-store-more-organizations')).toHaveTextContent('5 more organizations.')
    expect(within(sent).getByText(
      'Once a day, exactly this: numbers and organization names. Never user email addresses or their domains, never file names, never translation content.',
    )).toBeInTheDocument()
  })

  it('names the email domains a server we host and share sends', async () => {
    getAppStoreStatus.mockResolvedValue({ ...connected, shared: true })
    getAppStoreReport.mockResolvedValue({ ...report, organizations: [
      { id: '11', name: 'Acme Legal', email_domain: 'acme.example', total: { users: 4 } },
      { id: '12', name: 'Acme Labs' },
    ] })
    renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(await within(sent).findByRole('columnheader', { name: 'Email domain' })).toBeInTheDocument()
    expect(within(sent).getByTestId('app-store-organization-11')).toHaveTextContent('Acme Legal4acme.example')
    expect(within(sent).getByTestId('app-store-organization-12')).toHaveTextContent('Acme Labs0—')
    expect(within(sent).getByText(
      'Once a day, exactly this: numbers, organization names and each organization’s email domain. Never user email addresses, never file names, never translation content.',
    )).toBeInTheDocument()
  })

  it('keeps the email domains part when no listed organization has one', async () => {
    getAppStoreStatus.mockResolvedValue({ ...connected, shared: true })
    getAppStoreReport.mockResolvedValue({ ...report, organizations: [{ id: '12', name: 'Acme Labs' }] })
    renderPage()
    const sent = await screen.findByTestId('app-store-report')
    expect(await within(sent).findByRole('columnheader', { name: 'Email domain' })).toBeInTheDocument()
    expect(within(sent).getByText(/each organization’s email domain/)).toBeInTheDocument()
  })

  it('keeps the connection card when the report fails to load', async () => {
    getAppStoreStatus.mockResolvedValue(connected)
    getAppStoreReport.mockRejectedValue(new Error('Counting failed.'))
    renderPage()
    expect(await screen.findByText(/Couldn't load the report: Counting failed\./)).toBeInTheDocument()
    expect(screen.getByTestId('app-store-state')).toHaveTextContent('Connected')
  })

  it('loads the report again after a disconnect', async () => {
    getAppStoreStatus.mockResolvedValue(connected)
    disconnectAppStore.mockResolvedValue(undefined)
    const user = renderPage()
    await screen.findByTestId('app-store-usage-new_human_words')
    expect(getAppStoreReport).toHaveBeenCalledTimes(1)
    await user.click(screen.getByTestId('app-store-disconnect'))
    await user.click(await screen.findByTestId('app-store-disconnect-confirm'))
    await waitFor(() => expect(getAppStoreReport).toHaveBeenCalledTimes(2))
  })

  it('marks the Start page’s steps stale after a disconnect and after a sync', async () => {
    getAppStoreStatus.mockResolvedValue(connected)
    disconnectAppStore.mockResolvedValue({ store_told: true })
    syncAppStore.mockResolvedValue({})
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
    const steps = () => qc.getQueryState(queryKeys.getStarted)?.isInvalidated
    qc.setQueryData(queryKeys.getStarted, { steps: [] })
    const user = renderPage('/integrations-store', qc)
    await user.click(await screen.findByTestId('app-store-sync'))
    await waitFor(() => expect(steps()).toBe(true))
    qc.setQueryData(queryKeys.getStarted, { steps: [] })
    expect(steps()).toBe(false)
    await user.click(screen.getByTestId('app-store-disconnect'))
    await user.click(await screen.findByTestId('app-store-disconnect-confirm'))
    await waitFor(() => expect(steps()).toBe(true))
  })

  it('offers to connect again when the store no longer knows this server', async () => {
    getAppStoreStatus.mockResolvedValue({
      ...notConnected, state: 'unknown_instance', warn: true,
      line: 'The Store does not know this server any more. Connect it again.',
    })
    renderPage()
    const chip = await screen.findByTestId('app-store-state')
    expect(chip).toHaveTextContent('Not connected')
    expectChipColor(chip, 'grey')
    expect(screen.getByTestId('app-store-warning'))
      .toHaveTextContent('The Store does not know this server any more. Connect it again.')
    expect(screen.getByTestId('app-store-connect')).toBeInTheDocument()
    expect(screen.queryByTestId('app-store-disconnect')).not.toBeInTheDocument()
    expect(screen.queryByTestId('app-store-notice')).not.toBeInTheDocument()
  })

  it('shows "Access valid until" only while the server has a key it may use', async () => {
    getAppStoreStatus.mockResolvedValue({ ...connected, state: 'expired', warn: true, key_expires_at: undefined })
    renderPage()
    expect(await screen.findByTestId('app-store-state')).toHaveTextContent('Expired')
    expect(screen.queryByText('Access valid until')).not.toBeInTheDocument()
  })

  it('shows "Access valid until" for an active connection with a key', async () => {
    getAppStoreStatus.mockResolvedValue(connected)
    renderPage()
    expect(await screen.findByText('Access valid until')).toBeInTheDocument()
  })

  describe('in a browser east of UTC', () => {
    const tz = process.env.TZ
    // UTC+4 all year: a local-time rendering of 23:59 UTC falls on the next day.
    beforeEach(() => { process.env.TZ = 'Asia/Dubai' })
    afterEach(() => { process.env.TZ = tz })

    it('shows the license and access end dates as UTC dates, without a time', async () => {
      const licenseEnds = '2027-03-31T23:59:59Z'
      const accessEnds = '2027-04-14T23:59:59Z'
      expect(new Date(licenseEnds).getDate()).toBe(1) // the zone took effect
      getAppStoreStatus.mockResolvedValue({ ...connected, license_ends_at: licenseEnds, access_ends_at: accessEnds })
      renderPage()
      const license = (await screen.findByText('License ends')).nextElementSibling!
      const access = screen.getByText('Access ends').nextElementSibling!
      expect(license).toHaveTextContent(formatDate(licenseEnds, { timeZone: 'UTC' }))
      expect(license.textContent).toContain('31')
      expect(license.textContent).not.toContain(':')
      expect(access).toHaveTextContent(formatDate(accessEnds, { timeZone: 'UTC' }))
      expect(access.textContent).toContain('14')
      expect(access.textContent).not.toContain(':')
    })
  })

  it('announces the outcome the store sent back', async () => {
    getAppStoreStatus.mockResolvedValue(notConnected)
    renderPage('/integrations-store?result=sales')
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Thank you. Our team will contact you about a commercial license.'))
  })

  describe('back from a connect that began on Start', () => {
    function Where() {
      const loc = useLocation()
      return <p data-testid="where">{loc.pathname + loc.search}</p>
    }
    function renderWithWhere(path: string) {
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[path]}><IntegrationsStorePage /><Where /></MemoryRouter></QueryClientProvider>)
    }
    afterEach(() => endTrip())

    it('opens the Start page, where the card shows the next step', async () => {
      getAppStoreStatus.mockResolvedValue(connected)
      startTrip('store')
      renderWithWhere('/integrations-store?result=connected')
      await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/start$/))
      expect(toast.success).toHaveBeenCalledWith('This server is connected to the Store.')
    })

    it('stays on the Store page after a cancel', async () => {
      getAppStoreStatus.mockResolvedValue(notConnected)
      startTrip('store')
      renderWithWhere('/integrations-store?result=cancelled')
      await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/integrations-store$/))
    })

    it('stays on the Store page when the connect did not begin on Start', async () => {
      getAppStoreStatus.mockResolvedValue(connected)
      renderWithWhere('/integrations-store?result=connected')
      await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/integrations-store$/))
    })
  })
})
