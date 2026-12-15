// Pins the call link: the page opens one call expanded with its own link to
// copy, and a call the log no longer keeps says so instead of failing.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import LLMCallPage from './LLMCallPage'
import { ApiError } from '@/api/request'

const getOrgLLMCall = vi.fn()
vi.mock('@/api', async () => ({
  ApiError: (await import('@/api/request')).ApiError,
  getOrgLLMCall: (...a: unknown[]) => getOrgLLMCall(...a),
}))

function renderAt(path: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <Routes><Route path="/logs/:callId" element={<LLMCallPage />} /></Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  getOrgLLMCall.mockReset()
})

describe('LLM call page', () => {
  it('opens the call expanded, with a link back to the list and its own link to copy', async () => {
    getOrgLLMCall.mockResolvedValue({
      id: 'a-b_c', seq: 1, time: '2026-11-08T10:00:00Z', kind: 'qe', provider: 'openai', model: 'gpt', url: 'https://api.example.com/v1',
      status: 200, duration_ms: 120, user: 'Review this segment', system: '', request_body: '', response_body: '{}',
    })
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    renderAt('/logs/a-b_c')
    expect(await screen.findByText('Review this segment')).toBeInTheDocument()
    expect(getOrgLLMCall).toHaveBeenCalledWith('a-b_c')
    expect(screen.getByRole('link', { name: 'Logs' })).toHaveAttribute('href', '/logs')
    fireEvent.click(screen.getByTestId('llm-call-copy-link'))
    // The link names the call by its id, not its position in a list.
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/logs/a-b_c`))
  })

  it('says a call the log no longer keeps is gone', async () => {
    getOrgLLMCall.mockRejectedValue(new ApiError(404, 'LLM call not found'))
    renderAt('/logs/old')
    expect(await screen.findByText(/This call is no longer kept/)).toBeInTheDocument()
  })

  it('offers a retry when the call could not be loaded', async () => {
    getOrgLLMCall.mockRejectedValue(new ApiError(500, 'failed to load LLM call'))
    renderAt('/logs/x')
    await waitFor(() => expect(screen.queryByText(/This call is no longer kept/)).not.toBeInTheDocument())
    expect(await screen.findByRole('button', { name: /Retry/ })).toBeInTheDocument()
  })
})
