import { describe, expect, it, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { StoredXMLLimit } from '@/api'
import { queryKeys } from '@/lib/query-keys'

const api = vi.hoisted(() => ({ getXMLLimit: vi.fn(), setXMLLimit: vi.fn() }))
vi.mock('@/api', async importOriginal => ({ ...(await importOriginal<object>()), ...api }))

import { EditXMLLimitDialog } from './EditXMLLimitDialog'

const candidates: StoredXMLLimit['candidates'] = [
  { kind: 'attribute', name: 'maxlen', count: 2, samples: ['30', '45'], likely: true },
  { kind: 'tag', name: 'limit', count: 1, samples: ['12'], likely: true },
]

function renderDialog(onClose = vi.fn(), cached?: StoredXMLLimit) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  if (cached) qc.setQueryData(queryKeys.files.xmlLimit(7, 3), cached)
  const invalidate = vi.spyOn(qc, 'invalidateQueries')
  render(
    <QueryClientProvider client={qc}>
      <EditXMLLimitDialog projectId={7} fileId={3} fileName="strings.xml" onClose={onClose} />
    </QueryClientProvider>,
  )
  return { onClose, invalidate }
}

describe('EditXMLLimitDialog', () => {
  beforeEach(() => vi.resetAllMocks())

  it('opens on the limit the file is read with', async () => {
    api.getXMLLimit.mockResolvedValue({ limit: { kind: 'tag', name: 'limit' }, candidates })
    renderDialog()
    expect(await screen.findByTestId('xml-limit')).toHaveTextContent('limit')
    expect(screen.getByTestId('xml-limit')).toHaveTextContent('Tag')
  })

  it('opens on None for a file read without a limit', async () => {
    api.getXMLLimit.mockResolvedValue({ limit: { kind: '', name: '' }, candidates })
    renderDialog()
    expect(await screen.findByTestId('xml-limit')).toHaveTextContent('None')
  })

  it('saves the chosen limit, refreshes the file list and closes', async () => {
    const user = userEvent.setup()
    api.getXMLLimit.mockResolvedValue({ limit: { kind: '', name: '' }, candidates })
    api.setXMLLimit.mockResolvedValue({ id: 3 })
    const { onClose, invalidate } = renderDialog()

    await user.click(await screen.findByTestId('xml-limit'))
    await user.click(screen.getByTestId('xml-limit-option-attribute:maxlen'))
    await user.click(screen.getByTestId('xml-limit-submit'))

    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(api.setXMLLimit).toHaveBeenCalledWith(7, 3, { kind: 'attribute', name: 'maxlen' })
    // The file is segmented again: its row shows a new segment count.
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.files.byProject(7) })
  })

  it('says so when the file has nothing to read a limit from', async () => {
    api.getXMLLimit.mockResolvedValue({ limit: { kind: '', name: '' }, candidates: [] })
    renderDialog()
    await waitFor(() => expect(screen.getByTestId('xml-limit-dialog')).toHaveTextContent('strings.xml has no attribute or tag with whole numbers to read a limit from.'))
  })

  // Reopened right after a save, the cache still holds the limit from before
  // it. The form waits for the fresh read instead of starting from that.
  it('opens on the fresh limit, not the one cached before a save', async () => {
    api.getXMLLimit.mockResolvedValue({ limit: { kind: 'attribute', name: 'maxlen' }, candidates })
    renderDialog(vi.fn(), { limit: { kind: '', name: '' }, candidates })
    await waitFor(() => expect(screen.getByTestId('xml-limit')).toHaveTextContent('maxlen'))
  })
})
