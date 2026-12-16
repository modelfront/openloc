import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { queryKeys } from '@/lib/query-keys'
import { TestOrgBanner } from './TestOrgBanner'

const getMe = vi.fn()
const selectOrg = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => getMe(),
  selectOrg: (id: number) => selectOrg(id),
  listOrgs: () => Promise.resolve([]),
}))

function renderBanner() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><TestOrgBanner /></QueryClientProvider>)
}

describe('TestOrgBanner', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })
  beforeEach(() => {
    getMe.mockReset()
    selectOrg.mockReset()
  })

  it('says what a test organization is for and leads back to its organization', async () => {
    getMe.mockResolvedValue({ tenant_id: 7, tenant_name: 'Acme', test_of: 1 })
    selectOrg.mockResolvedValue({ token: 't' })
    const assign = vi.fn()
    vi.stubGlobal('location', { assign })
    renderBanner()

    const banner = await screen.findByTestId('session-banner')
    expect(banner).toHaveTextContent('You’re on Acme test. It’s completely separate from prod. Limits. For real work, use prod.Back to Acme prod')
    await userEvent.click(screen.getByText('Back to Acme prod'))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('/'))
    expect(selectOrg).toHaveBeenCalledWith(1)
  })

  it('says its usage does not count where a plan counts usage', async () => {
    getMe.mockResolvedValue({ tenant_id: 7, tenant_name: 'Acme', test_of: 1, usage_counted: true })
    renderBanner()
    expect(await screen.findByTestId('session-banner'))
      .toHaveTextContent('Limits. It does not count towards prod usage. For real work, use prod.')
  })

  it('keeps the limits in a card that opens on hover, and on a tap, a click or Enter', async () => {
    getMe.mockResolvedValue({ tenant_id: 7, tenant_name: 'Acme', test_of: 1 })
    renderBanner()
    const limits = await screen.findByRole('button', { name: 'Limits' })
    expect(screen.queryByTestId('test-org-limits')).toBeNull()

    await userEvent.hover(limits)
    const card = await screen.findByTestId('test-org-limits')
    expect(card).toHaveTextContent('Words a month100,000')
    expect(card).toHaveTextContent('of them new human words10,000')
    expect(card).toHaveTextContent('Storage1 GB')
    expect(card).toHaveTextContent('Projects and files are deleted 60 days after their last change.')
    expect(card).toHaveTextContent('Past a limit, new work stops until the next month.')
    await userEvent.unhover(limits)
    await waitFor(() => expect(screen.queryByTestId('test-org-limits')).toBeNull())

    // A phone has no hover: a tap is a click.
    await userEvent.pointer({ keys: '[TouchA]', target: limits })
    expect(await screen.findByTestId('test-org-limits')).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByTestId('test-org-limits')).toBeNull())

    limits.focus()
    await userEvent.keyboard('{Enter}')
    expect(await screen.findByTestId('test-org-limits')).toBeInTheDocument()
  })

  it('sends one request while the way back is open', async () => {
    getMe.mockResolvedValue({ tenant_id: 7, tenant_name: 'Acme', test_of: 1 })
    selectOrg.mockReturnValue(new Promise(() => {}))
    renderBanner()
    const back = await screen.findByText('Back to Acme prod')
    await userEvent.click(back)
    await waitFor(() => expect(selectOrg).toHaveBeenCalledTimes(1))
    await act(() => new Promise<void>(resolve => setTimeout(resolve, 0)))
    await userEvent.click(back)
    await act(() => new Promise<void>(resolve => setTimeout(resolve, 0)))
    expect(selectOrg).toHaveBeenCalledTimes(1)
  })

  it('sends one request for a double click faster than a render', async () => {
    getMe.mockResolvedValue({ tenant_id: 7, tenant_name: 'Acme', test_of: 1 })
    selectOrg.mockReturnValue(new Promise(() => {}))
    renderBanner()
    const back = await screen.findByText('Back to Acme prod')
    act(() => { fireEvent.click(back); fireEvent.click(back) })
    await act(() => new Promise<void>(resolve => setTimeout(resolve, 0)))
    expect(selectOrg).toHaveBeenCalledTimes(1)
  })

  it('lets Back be tried again after a failed switch', async () => {
    getMe.mockResolvedValue({ tenant_id: 7, tenant_name: 'Acme', test_of: 1 })
    selectOrg.mockRejectedValueOnce(new Error('offline')).mockReturnValue(new Promise(() => {}))
    renderBanner()
    const back = await screen.findByText('Back to Acme prod')
    await userEvent.click(back)
    await waitFor(() => expect(selectOrg).toHaveBeenCalledTimes(1))
    await act(() => new Promise<void>(resolve => setTimeout(resolve, 0)))
    await userEvent.click(back)
    await waitFor(() => expect(selectOrg).toHaveBeenCalledTimes(2))
  })

  it('sends nothing for a second click while the reload after a switch loads', async () => {
    getMe.mockResolvedValue({ tenant_id: 7, tenant_name: 'Acme', test_of: 1 })
    selectOrg.mockResolvedValue({ token: 't' })
    const assign = vi.fn()
    vi.stubGlobal('location', { assign })
    renderBanner()
    const back = await screen.findByText('Back to Acme prod')
    fireEvent.click(back)
    await waitFor(() => expect(assign).toHaveBeenCalledTimes(1))
    fireEvent.click(back)
    await act(async () => {})
    expect(selectOrg).toHaveBeenCalledTimes(1)
  })

  it('lets Back be clicked again when the reload after a switch did not leave the page', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    getMe.mockResolvedValue({ tenant_id: 7, tenant_name: 'Acme', test_of: 1 })
    selectOrg.mockResolvedValue({ token: 't' })
    // A reload the person cancelled at the leave-page prompt: the page stays.
    const assign = vi.fn()
    vi.stubGlobal('location', { assign })
    renderBanner()
    const back = await screen.findByText('Back to Acme prod')
    fireEvent.click(back)
    await waitFor(() => expect(assign).toHaveBeenCalledTimes(1))
    act(() => { vi.advanceTimersByTime(5000) })
    fireEvent.click(back)
    await waitFor(() => expect(selectOrg).toHaveBeenCalledTimes(2))
  })

  it('is not there in an organization of its own', async () => {
    getMe.mockResolvedValue({ tenant_id: 1, tenant_name: 'Acme' })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><TestOrgBanner /></QueryClientProvider>)
    await waitFor(() => expect(qc.getQueryState(queryKeys.auth.me)?.status).toBe('success'))
    expect(screen.queryByTestId('session-banner')).toBeNull()
  })
})
