import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { render, screen, cleanup, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { TMImport } from '@/api/tms'

import { TMImportHistoryDialog } from './TMImportHistoryDialog'

const listTMImports = vi.fn()
const downloadTMImportReport = vi.fn()
vi.mock('@/api/tms', () => ({
  listTMImports: (...args: unknown[]) => listTMImports(...args),
  downloadTMImportReport: (...args: unknown[]) => downloadTMImportReport(...args),
}))

function imp(over: Partial<TMImport>): TMImport {
  return {
    id: 1, tm_id: 70, tenant_id: 1, file_name: 'file.tmx', status: 'completed',
    total_units: 0, imported: 0, skipped: 0, breakdown: {}, on_conflict: 'newest', error_message: null,
    created_at: '2026-11-30T10:00:00Z', updated_at: '2026-11-30T10:00:05Z',
    ...over,
  }
}

const mqxliff = imp({
  id: 31, file_name: 'manual.mqxliff', total_units: 2423, imported: 57, skipped: 2366,
  breakdown: {
    locked: 2273, not_confirmed: 93, not_confirmed_statuses: { Edited: 93 },
    other_language_pairs: { 'en|fr-ca': 57 },
  },
})
const clean = imp({ id: 30, file_name: 'clean.tmx', total_units: 150, imported: 150 })
const broken = imp({ id: 29, file_name: 'broken.tmx', status: 'failed', error_message: 'The TMX file is not well-formed XML after entry 12.' })

function renderDialog(props: { openImportId?: number | null; onReviewConflicts?: () => void } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <TMImportHistoryDialog tmId={70} open onClose={() => {}} {...props} />
    </QueryClientProvider>,
  )
}

function row(id: number) {
  const el = screen.getAllByTestId('tm-import-row').find(r => r.dataset.importId === String(id))
  if (!el) throw new Error(`no row for import ${id}`)
  return within(el)
}

beforeEach(() => {
  listTMImports.mockReset()
  listTMImports.mockResolvedValue([mqxliff, clean, broken])
  downloadTMImportReport.mockReset()
  downloadTMImportReport.mockResolvedValue(undefined)
})
afterEach(cleanup)

describe('TMImportHistoryDialog', () => {
  it('opens on the latest import, with its counts and the reasons that happened', async () => {
    renderDialog()
    await screen.findAllByTestId('tm-import-row')
    const latest = row(31)
    expect(latest.getByTestId('tm-import-total')).toHaveTextContent('2,423')
    expect(latest.getByTestId('tm-import-imported')).toHaveTextContent('57')
    expect(latest.getByTestId('tm-import-skipped')).toHaveTextContent('2,366')
    expect(latest.getByTestId('tm-import-reason-locked')).toHaveTextContent('2,273 Locked (translate="no")')
    expect(latest.getByTestId('tm-import-reason-not_confirmed')).toHaveTextContent('93 Not confirmed')
    expect(latest.getByTestId('tm-import-reason-not_confirmed')).toHaveTextContent('93 × Edited')
    expect(latest.queryByTestId('tm-import-reason-duplicate_in_tm')).not.toBeInTheDocument()
    expect(latest.getByTestId('tm-import-status')).toHaveTextContent('Completed')
    // The other imports stay closed.
    expect(row(30).queryByTestId('tm-import-breakdown')).not.toBeInTheDocument()
  })

  it('warns about units imported in a language pair the TM does not have', async () => {
    renderDialog()
    const warning = await screen.findByTestId('tm-import-other-pairs')
    expect(warning).toHaveTextContent('57 ×')
    expect(warning).toHaveTextContent(/en\s*→\s*fr-ca/i)
  })

  it('downloads the skipped units of the import, and offers no download when nothing was skipped', async () => {
    renderDialog({ openImportId: 30 })
    await screen.findAllByTestId('tm-import-row')
    expect(row(30).getByTestId('tm-import-skipped')).toHaveTextContent('0')
    expect(row(30).queryByTestId('tm-import-report-download')).not.toBeInTheDocument()

    await userEvent.click(row(31).getByRole('button', { name: /manual\.mqxliff/ }))
    expect(row(31).getByTestId('tm-import-report-download')).toHaveTextContent('Download skipped unitsTMXCSV')
    await userEvent.click(row(31).getByRole('button', { name: 'TMX' }))
    await vi.waitFor(() => expect(downloadTMImportReport).toHaveBeenCalledWith(70, 31, 'tmx'))
    await vi.waitFor(() => expect(row(31).getByRole('button', { name: 'CSV' })).toBeEnabled())
    await userEvent.click(row(31).getByRole('button', { name: 'CSV' }))
    await vi.waitFor(() => expect(downloadTMImportReport).toHaveBeenLastCalledWith(70, 31, 'csv'))
  })

  it('offers no reasons and no download for an import that recorded none', async () => {
    listTMImports.mockResolvedValue([imp({ id: 12, file_name: 'early.xlf', total_units: 150, imported: 57, skipped: 93 })])
    renderDialog()
    await screen.findAllByTestId('tm-import-row')
    expect(row(12).getByTestId('tm-import-skipped')).toHaveTextContent('93')
    expect(row(12).getByTestId('tm-import-no-reasons')).toHaveTextContent('This import has no record of why its units were skipped.')
    expect(row(12).queryByTestId('tm-import-report-download')).not.toBeInTheDocument()
  })

  it('shows why a failed import failed', async () => {
    renderDialog({ openImportId: 29 })
    await screen.findAllByTestId('tm-import-row')
    expect(row(29).getByTestId('tm-import-status')).toHaveTextContent('Failed')
    expect(row(29).getByTestId('tm-import-error')).toHaveTextContent('not well-formed XML after entry 12')
  })

  it('shows an import that waits to start as waiting, and reads the list again until it ends', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const waiting = imp({ id: 32, file_name: 'next.tmx', status: 'pending' })
      listTMImports.mockResolvedValueOnce([waiting, clean]).mockResolvedValueOnce([{ ...waiting, status: 'processing' }, clean])
        .mockResolvedValue([{ ...waiting, status: 'completed', total_units: 9, imported: 9 }, clean])
      renderDialog()
      await screen.findAllByTestId('tm-import-row')
      expect(row(32).getByTestId('tm-import-status')).toHaveTextContent('Waiting')
      expect(row(32).getByTestId('tm-import-no-counts')).toHaveTextContent('Waiting to start. The server runs only a few imports at once, for your organization and in all.')
      expect(row(32).queryByTestId('tm-import-breakdown')).not.toBeInTheDocument()
      await vi.advanceTimersByTimeAsync(3000)
      await vi.waitFor(() => expect(row(32).getByTestId('tm-import-status')).toHaveTextContent('Importing'))
      expect(row(32).getByTestId('tm-import-no-counts')).toHaveTextContent('Counting the units in the file')
      expect(row(32).queryByTestId('tm-import-total')).not.toBeInTheDocument()
      await vi.advanceTimersByTimeAsync(3000)
      await vi.waitFor(() => expect(row(32).getByTestId('tm-import-status')).toHaveTextContent('Completed'))
      const calls = listTMImports.mock.calls.length
      await vi.advanceTimersByTimeAsync(9000)
      expect(listTMImports.mock.calls.length).toBe(calls)
    } finally {
      vi.useRealTimers()
    }
  })

  it('says so when nothing was imported yet', async () => {
    listTMImports.mockResolvedValue([])
    renderDialog()
    expect(await screen.findByText('Nothing has been imported into this TM yet.')).toBeInTheDocument()
  })

  it('names the conflict choice, what the conflicts did, and leads to the review of held ones', async () => {
    listTMImports.mockResolvedValue([imp({
      id: 40, file_name: 'vendor.tmx', total_units: 10, imported: 6, skipped: 4, on_conflict: 'review',
      breakdown: { overwritten: 0, kept_both: 0, held_for_review: 3, kept_existing: 1 },
    }), imp({
      id: 39, file_name: 'older.tmx', total_units: 5, imported: 5, on_conflict: 'newest',
      breakdown: { overwritten: 2 },
    })])
    const onReviewConflicts = vi.fn()
    renderDialog({ onReviewConflicts })
    await screen.findAllByTestId('tm-import-row')
    const latest = row(40)
    expect(latest.getByTestId('tm-import-on-conflict')).toHaveTextContent('Review each')
    expect(latest.getByTestId('tm-import-reason-held_for_review')).toHaveTextContent('3 Conflict: held for review')
    expect(latest.getByTestId('tm-import-reason-kept_existing')).toHaveTextContent('1 Conflict: kept the existing entry')
    await userEvent.click(latest.getByTestId('tm-import-review-conflicts'))
    expect(onReviewConflicts).toHaveBeenCalled()

    await userEvent.click(row(39).getByText('older.tmx'))
    expect(row(39).getByTestId('tm-import-on-conflict')).toHaveTextContent('Keep newest')
    expect(row(39).getByTestId('tm-import-reason-overwritten')).toHaveTextContent('2 Conflict: replaced the translation of an entry')
  })
})
