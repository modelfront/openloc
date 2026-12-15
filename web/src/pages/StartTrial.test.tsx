import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ApiError, type StoreTermsStatus } from '../api'
import { TEST_PAPERS } from '../test/fixtures/papers'

const getMe = vi.fn()
const getStoreTermsStatus = vi.fn()
const startWaitingTrial = vi.fn()
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return { ...actual, getMe: () => getMe(), getStoreTermsStatus: () => getStoreTermsStatus(), startWaitingTrial: () => startWaitingTrial() }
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
          <Route path="/start-trial" element={<p>start page</p>} />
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
    sessionStorage.clear()
    vi.stubGlobal('location', { ...window.location, assign })
  })

  it('an owner whose organization accepted before starts it with one click; a failed start offers both ways on', async () => {
    getMe.mockResolvedValue(me('owner'))
    getStoreTermsStatus.mockResolvedValue(waiting)
    startWaitingTrial.mockRejectedValueOnce(down()).mockResolvedValue({ ...waiting, trial_waiting: false })
    const user = userEvent.setup()
    renderAt(<StartTrial />)

    expect(await screen.findByRole('heading', { name: 'Your trial' })).toBeInTheDocument()
    expect(screen.getByText(/The trial lasts 14 days/)).toBeInTheDocument()
    expect(screen.queryByTestId('store-terms-accept')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Start trial' }))
    expect(await screen.findByText('The Store could not be reached to start your trial. Try again in a minute.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Continue to OpenLoc' })).toBeInTheDocument()
    expect(assign).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    await vi.waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
    expect(startWaitingTrial).toHaveBeenCalledTimes(2)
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
