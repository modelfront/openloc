// Pins how the AI and MT Logs tabs and the Logs page ask for their slice of the log (each tab
// its own kinds, the toggle narrowing to one, a job filter from the URL), and
// that the Logs tab shows only when the server keeps a log.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import AICallsPage from './AICallsPage'
import { queryKeys } from '@/lib/query-keys'
import MTCallsPage from '../mt/MTCallsPage'
import LLMCallsPage from '../LLMCallsPage'

const listOrgLLMCalls = vi.fn()
const getAppConfig = vi.fn()
const getMe = vi.fn()
vi.mock('@/api', () => ({
  listOrgLLMCalls: (...a: unknown[]) => listOrgLLMCalls(...a),
  getAppConfig: () => getAppConfig(),
  getMe: () => getMe(),
}))

const entry = (seq: number, kind: string, user: string) => ({
  seq, time: '2026-11-08T10:00:00Z', kind, provider: 'openai', model: 'gpt', status: 200, duration_ms: 120,
  job_id: 7, file_id: 3, user, system: '', request_body: '', response_body: '{}',
})

function renderAt(path: string, page: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>{page}</MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  listOrgLLMCalls.mockReset().mockResolvedValue({ data: [entry(2, 'qe', 'u')], cursor: 0, has_more: false, partial: false, oldest: '2026-11-07T10:00:00Z' })
  getAppConfig.mockReset().mockResolvedValue({ llm_log: true })
  getMe.mockReset().mockResolvedValue({ role: 'admin', is_platform_admin: false })
})

describe('Logs tabs', () => {
  it('asks the AI tab for the review kinds only, and narrows with the toggle', async () => {
    renderAt('/ai/logs', <AICallsPage />)
    await waitFor(() => expect(listOrgLLMCalls).toHaveBeenCalledWith({ kinds: ['qe', 'ape', 'extension'], jobId: undefined, fileId: undefined }, 0))
    expect(await screen.findByText('openai · gpt')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('radio', { name: 'APE' }))
    await waitFor(() => expect(listOrgLLMCalls).toHaveBeenLastCalledWith({ kinds: ['ape'], jobId: undefined, fileId: undefined }, 0))
    expect(screen.getByRole('button', { name: /Clear filters \(1\)/ })).toBeInTheDocument()
  })

  it('asks the MT tab for MT calls only, with no kind toggle', async () => {
    renderAt('/mt/logs', <MTCallsPage />)
    await waitFor(() => expect(listOrgLLMCalls).toHaveBeenCalledWith({ kinds: ['mt'], jobId: undefined, fileId: undefined }, 0))
    expect(screen.queryByRole('radiogroup', { name: 'Call kind' })).not.toBeInTheDocument()
  })

  it('asks the Logs page for every kind', async () => {
    renderAt('/logs', <LLMCallsPage />)
    await waitFor(() => expect(listOrgLLMCalls).toHaveBeenCalledWith({ kinds: ['mt', 'qe', 'ape', 'extension'], jobId: undefined, fileId: undefined }, 0))
    expect(screen.getByRole('radio', { name: 'MT' })).toBeInTheDocument()
  })

  it('reads a job filter from the URL and shows it', async () => {
    renderAt('/ai/logs?job_id=7', <AICallsPage />)
    await waitFor(() => expect(listOrgLLMCalls).toHaveBeenCalledWith({ kinds: ['qe', 'ape', 'extension'], jobId: 7, fileId: undefined }, 0))
    expect(screen.getByText('Job #7')).toBeInTheDocument()
  })

  it('shows the Logs tab when the server keeps a log', async () => {
    renderAt('/ai/logs', <AICallsPage />)
    expect(await screen.findByRole('link', { name: 'Logs' })).toHaveAttribute('href', '/ai/logs')
  })

  it('leaves the Logs tab out once the config says there is no log', async () => {
    getAppConfig.mockResolvedValue({ llm_log: false })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    // The config is in the cache before the first render, so the tab row is
    // drawn from it, not from a still-loading query.
    qc.setQueryData(queryKeys.docs.appConfig(), { llm_log: false })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/ai/logs']}><AICallsPage /></MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByText('openai · gpt')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Logs' })).toBeNull()
  })

  it('warns when the log could not be read in full instead of saying it is empty', async () => {
    listOrgLLMCalls.mockResolvedValue({ data: [], cursor: 0, has_more: false, partial: true })
    renderAt('/mt/logs', <MTCallsPage />)
    expect(await screen.findByTestId('llm-calls-partial')).toHaveTextContent(/could not be read in full/)
    expect(screen.queryByText(/Run Apply MT with an AI engine/)).toBeNull()
  })

  it('links a platform owner to every organization\'s calls', async () => {
    getMe.mockResolvedValue({ role: 'admin', is_platform_admin: true })
    renderAt('/mt/logs', <MTCallsPage />)
    expect(await screen.findByRole('link', { name: 'All organizations' })).toHaveAttribute('href', '/platform/logs')
  })

  it('says the log is empty instead of showing nothing', async () => {
    listOrgLLMCalls.mockResolvedValue({ data: [], cursor: 0, has_more: false, partial: false })
    renderAt('/mt/logs', <MTCallsPage />)
    expect(await screen.findByText(/Run Apply MT with an AI engine/)).toBeInTheDocument()
  })
})
