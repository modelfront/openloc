import { describe, it, expect, vi, afterEach } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { queryKeys } from '@/lib/query-keys'

const mockUpdate = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/api')>(),
  updateQAProfileScope: (...a: unknown[]) => mockUpdate(...a),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

import { QAScopeSettings } from './QAScopeSettings'

afterEach(() => {
  cleanup()
  mockUpdate.mockReset()
})

function renderSettings(scope: unknown) {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  const invalidate = vi.spyOn(qc, 'invalidateQueries')
  const view = render(
    <QueryClientProvider client={qc}><QAScopeSettings profileId={7} scope={scope} /></QueryClientProvider>,
  )
  const rerender = (next: unknown) =>
    view.rerender(<QueryClientProvider client={qc}><QAScopeSettings profileId={7} scope={next} /></QueryClientProvider>)
  return { invalidate, rerender }
}

describe('QAScopeSettings', () => {
  it('reads a profile with no scope as every segment', () => {
    renderSettings({})
    for (const id of ['locked', 'origin-ice', 'origin-human', 'status-untranslated', 'status-confirmed']) {
      expect(screen.getByTestId(`qa-scope-${id}`), id).toBeChecked()
    }
  })

  it('shows a stored scope: a left-out kind is unticked', () => {
    renderSettings({ exclude_locked: true, exclude_origins: ['ice', 'mt'], exclude_statuses: ['untranslated'] })
    expect(screen.getByTestId('qa-scope-locked')).not.toBeChecked()
    expect(screen.getByTestId('qa-scope-origin-ice')).not.toBeChecked()
    expect(screen.getByTestId('qa-scope-origin-mt')).not.toBeChecked()
    expect(screen.getByTestId('qa-scope-origin-fuzzy_tm')).toBeChecked()
    expect(screen.getByTestId('qa-scope-status-untranslated')).not.toBeChecked()
  })

  it('saves each change at once and refreshes the profile and the list', async () => {
    mockUpdate.mockResolvedValue({ id: 7 })
    const { invalidate } = renderSettings({ exclude_locked: false, exclude_origins: ['ice'], exclude_statuses: [] })
    await userEvent.click(screen.getByTestId('qa-scope-locked'))
    await waitFor(() => expect(mockUpdate).toHaveBeenCalledWith(7, {
      exclude_locked: true, exclude_origins: ['ice'], exclude_statuses: [],
    }))
    await userEvent.click(screen.getByTestId('qa-scope-origin-ice'))
    await waitFor(() => expect(mockUpdate).toHaveBeenLastCalledWith(7, {
      exclude_locked: true, exclude_origins: [], exclude_statuses: [],
    }))
    await waitFor(() => {
      const keys = invalidate.mock.calls.map(c => JSON.stringify(c[0]?.queryKey))
      expect(keys).toContain(JSON.stringify(queryKeys.qaProfile.detail(7)))
      expect(keys).toContain(JSON.stringify(queryKeys.qaProfiles.all))
    })
    expect(await screen.findByTestId('qa-scope-save-status')).toHaveTextContent('Saved')
  })

  it('keeps the last ticked status, so the scope always checks something', async () => {
    renderSettings({ exclude_statuses: ['untranslated', 'draft'] })
    const last = screen.getByTestId('qa-scope-status-confirmed')
    expect(last).toBeChecked()
    expect(last).toBeDisabled()
    expect(screen.getByTestId('qa-scope-status-draft')).toBeEnabled()
    // The reason is a tooltip; the box keeps its own description, so the row never changes height.
    expect(screen.getByText('Confirmed or auto-approved')).toBeInTheDocument()
    await userEvent.hover(last.closest('label')!.parentElement!)
    expect(await screen.findByText('At least one stays checked, or QA would check nothing.')).toBeInTheDocument()
  })

  it('puts the stored scope back when a save fails', async () => {
    mockUpdate.mockRejectedValue(new Error('boom'))
    renderSettings({})
    await userEvent.click(screen.getByTestId('qa-scope-origin-mt'))
    expect(mockUpdate).toHaveBeenCalledOnce()
    await waitFor(() => expect(screen.getByTestId('qa-scope-origin-mt')).toBeChecked())
  })

  it('follows a refetched profile', () => {
    const { rerender } = renderSettings({})
    rerender({ exclude_locked: true })
    expect(screen.getByTestId('qa-scope-locked')).not.toBeChecked()
  })
})
