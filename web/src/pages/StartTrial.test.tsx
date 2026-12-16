import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ApiError, type StoreTermsStatus } from '../api'
import { TEST_PAPERS } from '../test/fixtures/papers'

const getMe = vi.fn()
const getStoreTermsStatus = vi.fn()
const startWaitingTrial = vi.fn()
const startSignupTrial = vi.fn()
// A server we host has a region; a customer's own server has none. `load`
// replaces the answer, to hold it back or make it fail.
const hosting: { region: string | undefined; load?: () => Promise<unknown> } = { region: 'eu' }
const authConfig = () => ({ google_enabled: false, microsoft_enabled: false, dev_login_enabled: false, hosting_region: hosting.region })
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return { ...actual, getMe: () => getMe(), getStoreTermsStatus: () => getStoreTermsStatus(), startWaitingTrial: () => startWaitingTrial(), startSignupTrial: () => startSignupTrial(),
    getAuthConfig: () => (hosting.load ? hosting.load() : Promise.resolve(authConfig())) }
})

import StartTrial, { StartTrialRedirect } from './StartTrial'
import { queryKeys } from '@/lib/query-keys'

const waiting: StoreTermsStatus = { shipped: true, accepted: true, sign_in_required: false, trial_waiting: true, markdown: '## Use of the Store', preinstalled: [], papers: [] }
const me = (role: string, extra = {}) => ({
  id: 1, email: 'a@acme.test', name: 'A', needs_org_selection: false, tenant_id: 3, tenant_name: 'Acme', role, ...extra,
})
const down = () => new ApiError(503, 'The Store could not be reached to start your trial. Try again in a minute.')

function renderAt(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return { qc, ...render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/projects']}>
        {ui}
        <Routes>
          <Route path="/free-trial" element={<p>start page</p>} />
          <Route path="/store-terms" element={<p>accept page</p>} />
          <Route path="/" element={<p>app home</p>} />
          <Route path="*" element={null} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  ) }
}

describe('StartTrial', () => {
  const assign = vi.fn()
  beforeEach(() => {
    assign.mockReset()
    startWaitingTrial.mockReset()
    startSignupTrial.mockReset()
    sessionStorage.clear()
    hosting.region = 'eu'
    hosting.load = undefined
    vi.stubGlobal('location', { ...window.location, assign })
  })

  it('an owner whose organization accepted before starts it with one click; a failed start offers both ways on', async () => {
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockResolvedValue(waiting)
    startWaitingTrial.mockRejectedValueOnce(down()).mockResolvedValue({ ...waiting, trial_waiting: false })
    const user = userEvent.setup()
    renderAt(<StartTrial />)

    expect(await screen.findByRole('heading', { name: 'Try OpenLoc free and easy' })).toBeInTheDocument()
    expect(screen.getByText('Start your 14-day free trial with managed hosting')).toBeInTheDocument()
    const perks = screen.getByTestId('trial-perks')
    expect(perks).toHaveTextContent('Fully featuredAdd your team, vendors, AI, integrations and more')
    expect(perks).toHaveTextContent('Data privacySOC 2 certified private cloud in the EU, your AI only, deleted after 30 days')
    expect(perks).toHaveTextContent(/Data privacy.*No credit card$/)
    expect(await screen.findByTestId('hosting-region')).toHaveTextContent('You’re on EU hosting. Your data is stored in the EU.')
    expect(screen.queryByTestId('store-terms-accept')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Start trial' }))
    expect(await screen.findByText('The Store could not be reached to start your trial. Try again in a minute.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Continue to OpenLoc' })).toBeInTheDocument()
    expect(assign).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
    expect(startWaitingTrial).toHaveBeenCalledTimes(2)
  })

  it('on a customer\'s own server the trial is for commercial use, on their infra', async () => {
    hosting.region = undefined
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockResolvedValue(waiting)
    renderAt(<StartTrial />)

    expect(await screen.findByText('Start your 14-day free trial for commercial use as a translation vendor')).toBeInTheDocument()
    const perks = screen.getByTestId('trial-perks')
    expect(perks).toHaveTextContent('Data privacyYour infra, your AI only')
    expect(perks).not.toHaveTextContent(/SOC 2|deleted/)
  })

  it('on a server we host, says nothing about the hosting until the server settings are in', async () => {
    getMe.mockResolvedValue(me('owner', { org_pending: true, tenant_status: 'pending', trial_waiting: true }))
    let answer: (value: unknown) => void = () => {}
    hosting.load = () => new Promise(resolve => { answer = resolve })
    renderAt(<StartTrial />)

    await vi.waitFor(() => expect(getMe).toHaveBeenCalled())
    await act(async () => { await Promise.resolve() })
    expect(screen.queryByText(/commercial use|Your infra/)).toBeNull()
    expect(screen.queryByRole('button', { name: 'Start trial' })).toBeNull()

    await act(async () => { answer(authConfig()) })
    expect(await screen.findByText('Start your 14-day free trial with managed hosting')).toBeInTheDocument()
    expect(screen.queryByText(/commercial use|Your infra/)).toBeNull()
  })

  it('when the server settings fail to load, offers to retry instead of guessing how the trial is hosted', async () => {
    getMe.mockResolvedValue(me('owner', { org_pending: true, tenant_status: 'pending', trial_waiting: true }))
    hosting.load = () => Promise.reject(new Error('offline'))
    renderAt(<StartTrial />)

    expect(await screen.findByText(/Couldn't load the your trial: offline/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(screen.queryByText(/commercial use|Your infra/)).toBeNull()
    expect(screen.queryByRole('button', { name: 'Start trial' })).toBeNull()
  })

  it('the owner of a new organization starts its trial with one click; a failed start offers only to try again', async () => {
    getStoreTermsStatus.mockReset()
    getMe.mockResolvedValue(me('owner', { org_pending: true, tenant_status: 'pending', trial_waiting: true }))
    startSignupTrial.mockRejectedValueOnce(down()).mockResolvedValue({ status: 'approved', trial_refused: '' })
    const user = userEvent.setup()
    renderAt(<StartTrial />)

    const start = await screen.findByRole('button', { name: 'Start trial' })
    expect(screen.getByRole('heading', { name: 'Try OpenLoc free and easy' })).toBeInTheDocument()
    expect(startSignupTrial).not.toHaveBeenCalled()
    await user.click(start)
    const again = await screen.findByRole('button', { name: 'Try again' })
    expect(screen.queryByRole('button', { name: 'Continue to OpenLoc' })).toBeNull()
    expect(assign).not.toHaveBeenCalled()
    await user.click(again)
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
    expect(startWaitingTrial).not.toHaveBeenCalled()
    // The server refuses this call to an organization that is not approved.
    expect(getStoreTermsStatus).not.toHaveBeenCalled()
  })

  it('a new organization whose trial started in another tab goes on', async () => {
    getMe.mockResolvedValue(me('owner', { org_pending: true, tenant_status: 'pending', trial_waiting: true }))
    startSignupTrial.mockRejectedValue(new ApiError(409, 'This organization has no trial to start.'))
    renderAt(<StartTrial />)
    await userEvent.click(await screen.findByRole('button', { name: 'Start trial' }))
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
  })

  it('the owner of a new organization whose trial was refused goes to the page that says why', async () => {
    getStoreTermsStatus.mockReset()
    getStoreTermsStatus.mockRejectedValue(new ApiError(403, 'Your organization is waiting for approval.'))
    getMe.mockResolvedValue(me('owner', { org_pending: true, tenant_status: 'pending' }))
    renderAt(<StartTrial />)
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
    expect(getStoreTermsStatus).not.toHaveBeenCalled()
  })

  it('an owner whose organization has not accepted is sent to tick first, on a shared server too', async () => {
    getMe.mockResolvedValue(me('admin'))
    for (const status of [{ ...waiting, accepted: false }, { ...waiting, accepted: false, sign_in_required: true, papers: TEST_PAPERS }]) {
      getStoreTermsStatus.mockResolvedValue(status)
      const view = renderAt(<StartTrial />)
      expect(await screen.findByText('accept page')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Start trial' })).toBeNull()
      view.unmount()
    }
    expect(startWaitingTrial).not.toHaveBeenCalled()
  })

  it('a member, or an operator signed in as an owner, is sent on without asking for the trial status', async () => {
    getStoreTermsStatus.mockReset()
    getStoreTermsStatus.mockResolvedValue(waiting)
    for (const who of [me('linguist'), me('owner', { impersonating: true })]) {
      getMe.mockResolvedValue(who)
      const view = renderAt(<StartTrial />)
      await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
      expect(screen.queryByRole('button', { name: 'Start trial' })).toBeNull()
      view.unmount()
      assign.mockReset()
    }
    expect(getStoreTermsStatus).not.toHaveBeenCalled()
  })

  it('the redirect sends an owner or admin there only while a trial waits; for anyone else it asks nothing', async () => {
    getStoreTermsStatus.mockReset()
    getStoreTermsStatus.mockResolvedValue(waiting)
    for (const role of ['owner', 'admin']) {
      getMe.mockResolvedValue(me(role))
      const view = renderAt(<StartTrialRedirect />)
      expect(await screen.findByText('start page')).toBeInTheDocument()
      view.unmount()
    }
    // Only an owner or admin may start a trial; nobody else needs the status (a portal customer is refused it).
    getStoreTermsStatus.mockClear()
    for (const who of [me('linguist'), me('manager'), me('customer'), me('owner', { impersonating: true })]) {
      getMe.mockResolvedValue(who)
      const view = renderAt(<StartTrialRedirect />)
      await vi.waitFor(() => expect(view.qc.getQueryData(queryKeys.auth.me)).toEqual(who))
      expect(screen.queryByText('start page')).toBeNull()
      view.unmount()
    }
    expect(getStoreTermsStatus).not.toHaveBeenCalled()
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockResolvedValue({ ...waiting, trial_waiting: false })
    const view = renderAt(<StartTrialRedirect />)
    await vi.waitFor(() => expect(view.qc.getQueryData(queryKeys.storeTerms)).toEqual({ ...waiting, trial_waiting: false }))
    expect(screen.queryByText('start page')).toBeNull()
  })

  it('"Continue to OpenLoc" after a failed start goes into the app, and the redirect leaves it there for this session', async () => {
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockResolvedValue(waiting)
    startWaitingTrial.mockRejectedValue(down())
    const user = userEvent.setup()
    const view = renderAt(<StartTrial />)
    await user.click(await screen.findByRole('button', { name: 'Start trial' }))
    await user.click(await screen.findByRole('button', { name: 'Continue to OpenLoc' }))
    expect(await screen.findByText('app home')).toBeInTheDocument()
    view.unmount()

    const again = renderAt(<StartTrialRedirect />)
    await vi.waitFor(() => expect(again.qc.getQueryData(queryKeys.storeTerms)).toEqual(waiting))
    expect(screen.queryByText('start page')).toBeNull()
  })
})
