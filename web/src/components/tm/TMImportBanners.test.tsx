import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import type { TMImport } from '@/api/tms'
import { queryKeys } from '@/lib/query-keys'
import { TMImportBanners } from './TMImportBanners'

const listTMConflicts = vi.fn()
vi.mock('@/api/tm-conflicts', () => ({
  listTMConflicts: (...args: unknown[]) => listTMConflicts(...args),
}))

function running(over: Partial<TMImport>): TMImport {
  return {
    id: 1, tm_id: 70, tenant_id: 1, file_name: 'strings.tmx', status: 'processing',
    total_units: 5, imported: 2, skipped: 1, breakdown: {}, on_conflict: 'newest', error_message: null,
    created_at: '2026-11-30T10:00:00Z', updated_at: '2026-11-30T10:00:05Z',
    ...over,
  }
}

function renderBanners(activeImport: TMImport | null, onReviewConflicts = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const ui = (imp: TMImport | null) => (
    <QueryClientProvider client={qc}>
      <TMImportBanners tmId={70} uploadProgress={null} onCancelUpload={() => {}} activeImport={imp} onReviewConflicts={onReviewConflicts} />
    </QueryClientProvider>
  )
  const view = render(ui(activeImport))
  return { onReview: onReviewConflicts, qc, rerender: (imp: TMImport | null) => view.rerender(ui(imp)) }
}

beforeEach(() => {
  listTMConflicts.mockReset()
  listTMConflicts.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 0 })
})
afterEach(cleanup)

describe('TMImportBanners', () => {
  it('counts the units done, imported and skipped, against the file total', () => {
    renderBanners(running({}))
    expect(screen.getByTestId('tm-import-progress')).toHaveTextContent('Importing... 3 / 5 units')
  })

  it('names a one-unit file in the singular', () => {
    renderBanners(running({ total_units: 1, imported: 0, skipped: 0 }))
    // The progress bar's own text follows the sentence, so no end anchor.
    expect(screen.getByTestId('tm-import-progress')).toHaveTextContent(/Importing\.\.\. 0 \/ 1 unit(?!s)/)
  })

  it('says that an import waits to start, with no count', () => {
    renderBanners(running({ status: 'pending', total_units: 0, imported: 0, skipped: 0 }))
    expect(screen.getByTestId('tm-import-progress')).toHaveTextContent(/^Waiting to start\. The server runs only a few imports at once, for your organization and in all\.$/)
    expect(screen.getByTestId('tm-import-progress')).not.toHaveTextContent('units')
  })

  it('says that it counts the file, with no numbers, until the total is known', () => {
    renderBanners(running({ total_units: 0, imported: 0, skipped: 0 }))
    expect(screen.getByTestId('tm-import-progress')).toHaveTextContent(/^Counting the units in the file\.\.\.$/)
    expect(screen.queryByRole('progressbar')).toBeNull()
  })

  it('shows no import banner once the import is over', () => {
    renderBanners(running({ status: 'completed' }))
    expect(screen.queryByTestId('tm-import-progress')).toBeNull()
  })

  it('says how many held conflicts wait, and opens their review', async () => {
    listTMConflicts.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 3 })
    const { onReview } = renderBanners(null)
    const banner = await screen.findByTestId('tm-conflicts-banner')
    expect(listTMConflicts).toHaveBeenCalledWith(70, 0, 1)
    expect(banner).toHaveTextContent('3 imported units wait for a decision: the TM has another translation for their source.')
    await userEvent.click(screen.getByTestId('tm-conflicts-banner-review'))
    expect(onReview).toHaveBeenCalled()
  })

  it('shows no conflict banner while none wait, nor while an import runs', async () => {
    const first = renderBanners(null)
    await vi.waitFor(() => expect(first.qc.getQueryData(queryKeys.tm.conflictCount(70))).toBe(0))
    expect(screen.queryByTestId('tm-conflicts-banner')).toBeNull()
    cleanup()
    listTMConflicts.mockResolvedValue({ data: [], cursor: 0, has_more: false, total: 2 })
    const second = renderBanners(null)
    await screen.findByTestId('tm-conflicts-banner')
    second.rerender(running({}))
    expect(screen.queryByTestId('tm-conflicts-banner')).toBeNull()
  })
})
