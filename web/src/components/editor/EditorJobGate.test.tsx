import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import { ApiError } from '@/api/request'
import { queryKeys } from '@/lib/query-keys'

const getJob = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getJob: (...a: unknown[]) => getJob(...a),
}))

import { EditorJobGate } from './EditorJobGate'

function renderGate() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <EditorJobGate jobId={3}><div data-testid="editor">editor</div></EditorJobGate>
    </QueryClientProvider>,
  )
  return qc
}

describe('EditorJobGate', () => {
  it("says why the server refuses a job, and mounts nothing of the editor", async () => {
    getJob.mockRejectedValue(new ApiError(403, 'You can open this only while you have an open task on it.'))
    renderGate()
    expect(await screen.findByText(/You can open this only while you have an open task on it\./)).toBeInTheDocument()
    expect(screen.queryByTestId('editor')).toBeNull()
  })

  it('opens the editor once the job loads', async () => {
    getJob.mockResolvedValue({ id: 3 })
    renderGate()
    expect(await screen.findByTestId('editor')).toBeInTheDocument()
  })

  it('keeps the editor open when a later read of the job fails', async () => {
    getJob.mockResolvedValueOnce({ id: 3 }).mockRejectedValue(new ApiError(502, 'Bad gateway'))
    const qc = renderGate()
    expect(await screen.findByTestId('editor')).toBeInTheDocument()

    await qc.refetchQueries({ queryKey: queryKeys.job.detail(3) })
    expect(qc.getQueryState(queryKeys.job.detail(3))?.status).toBe('error')
    expect(screen.getByTestId('editor')).toBeInTheDocument()
  })
})
