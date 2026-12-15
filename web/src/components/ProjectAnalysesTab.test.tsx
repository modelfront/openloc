import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, within, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

vi.mock('../api/analyses', async () => {
  const actual = await vi.importActual<typeof import('../api/analyses')>('../api/analyses')
  return { ...actual, listAnalyses: vi.fn(), getAnalysis: vi.fn(), deleteAnalysis: vi.fn() }
})

import { listAnalyses, getAnalysis, deleteAnalysis, type Analysis } from '../api/analyses'
import ProjectAnalysesTab from './ProjectAnalysesTab'
import { analysisRow, orgBands } from '@/test/fixtures/analysis'
import { mockVirtualViewport } from '@/test/virtual-viewport'

const analysis = (id: number, name: string, status: Analysis['status'] = 'completed'): Analysis => ({
  id, name, status, tenant_id: 1, project_id: 1, source_language: 'en', job_ids: [1, 2],
  created_at: '2026-10-01T10:00:00Z', completed_at: '2026-10-01T10:01:00Z',
  settings_snapshot: '', is_auto: false, deleted_at: '', analysis_bands: null,
})

function renderTab() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <ProjectAnalysesTab projectId={1} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.mocked(listAnalyses).mockResolvedValue([
    analysis(1, 'First run'), analysis(2, 'Second run'), analysis(3, 'Still running', 'running'),
  ])
  vi.mocked(getAnalysis).mockImplementation(async id => ({ analysis: analysis(id, `Analysis ${id}`), breakdowns: [] }))
})

describe('ProjectAnalysesTab vendor analyses', () => {
  it("names the vendor on a vendor's analysis, which the client may delete like its own", async () => {
    vi.mocked(listAnalyses).mockResolvedValue([
      { ...analysis(4, 'Vendor run'), vendor_tenant_id: 9, vendor_name: 'Acme Vendors' },
      analysis(1, 'First run'),
    ])
    renderTab()

    const vendorRow = await screen.findByTestId('analysis-row-4')
    expect(within(vendorRow).getByTestId('vendor-name')).toHaveTextContent('Acme Vendors')
    expect(within(screen.getByTestId('analysis-row-1')).queryByTestId('vendor-name')).toBeNull()
    expect(within(vendorRow).getByRole('button', { name: 'Delete Vendor run' })).toBeInTheDocument()
  })
})

describe('ProjectAnalysesTab accordion', () => {
  it('each completed row has a collapsed disclosure arrow', async () => {
    renderTab()

    await screen.findByTestId('analysis-row-1')
    expect(within(screen.getByTestId('analysis-row-1')).getByRole('button', { name: 'First run' }))
      .toHaveAttribute('aria-expanded', 'false')
    // The toggle is the row's one tab stop: the name inside it takes no focus.
    expect(within(screen.getByTestId('analysis-row-1')).getByText('First run')).not.toHaveAttribute('tabindex')
    expect(screen.queryByTestId('analysis-detail-1')).not.toBeInTheDocument()
  })

  it('opens the details directly under the clicked row', async () => {
    renderTab()

    fireEvent.click(await screen.findByTestId('analysis-row-2'))

    const detail = await screen.findByTestId('analysis-detail-2')
    // The detail row is the very next row after its analysis, not under the table.
    expect(screen.getByTestId('analysis-row-2').nextElementSibling).toBe(detail.closest('tr'))
    const toggle = within(screen.getByTestId('analysis-row-2')).getByRole('button', { name: 'Second run' })
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(toggle).toHaveAttribute('aria-controls', detail.id)
  })

  it('the arrow toggles too, once per click', async () => {
    renderTab()

    const toggle = within(await screen.findByTestId('analysis-row-1')).getByRole('button', { name: 'First run' })
    fireEvent.click(toggle)
    expect(await screen.findByTestId('analysis-detail-1')).toBeInTheDocument()
    fireEvent.click(toggle)
    expect(screen.queryByTestId('analysis-detail-1')).not.toBeInTheDocument()
  })

  it('one open at a time: opening another closes the first', async () => {
    renderTab()

    fireEvent.click(await screen.findByTestId('analysis-row-1'))
    await screen.findByTestId('analysis-detail-1')
    fireEvent.click(screen.getByTestId('analysis-row-2'))

    expect(await screen.findByTestId('analysis-detail-2')).toBeInTheDocument()
    expect(screen.queryByTestId('analysis-detail-1')).not.toBeInTheDocument()
  })

  it('a row still running cannot be opened', async () => {
    renderTab()

    const row = await screen.findByTestId('analysis-row-3')
    expect(within(row).getByRole('button', { name: 'Still running' })).toBeDisabled()
    fireEvent.click(row)
    expect(screen.queryByTestId('analysis-detail-3')).not.toBeInTheDocument()
  })

  it('Delete does not open the row', async () => {
    renderTab()

    fireEvent.click(within(await screen.findByTestId('analysis-row-1')).getByRole('button', { name: 'Delete First run' }))
    expect(screen.queryByTestId('analysis-detail-1')).not.toBeInTheDocument()
  })
})

describe('ProjectAnalysesTab Expand', () => {
  it('opens every count in a full-window dialog, named after the analysis, with its download', async () => {
    vi.mocked(getAnalysis).mockImplementation(async id => ({
      analysis: analysis(id, `Analysis ${id}`),
      breakdowns: [analysisRow({ id: 1, job_id: 1, job_name_snapshot: 'a.docx', target_language: 'de' })],
    }))
    renderTab()
    fireEvent.click(await screen.findByTestId('analysis-row-1'))
    const detail = await screen.findByTestId('analysis-detail-1')
    // The page shows one metric at a time.
    expect(within(detail).getByRole('radiogroup', { name: 'Metric' })).toBeInTheDocument()

    fireEvent.click(await within(detail).findByRole('button', { name: 'Expand' }))

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('heading', { name: 'Analysis 1' })).toBeInTheDocument()
    expect(within(dialog).getByTestId('analysis-full-table')).toBeInTheDocument()
    expect(within(dialog).getAllByRole('columnheader', { name: 'Segments' })).toHaveLength(7)
    expect(within(dialog).getAllByRole('columnheader', { name: 'Characters' })).toHaveLength(7)
    // A labelled button: an icon alone is easy to miss on a full window.
    expect(within(dialog).getByRole('button', { name: 'Download' })).toBeEnabled()

    fireEvent.keyDown(dialog, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    // Closing leaves the row open on the page.
    expect(screen.getByTestId('analysis-detail-1')).toBeInTheDocument()
  })

  it('closing the window resets its search and Totals, so it opens fresh', async () => {
    renderTab()
    fireEvent.click(await screen.findByTestId('analysis-row-1'))
    const expand = await within(await screen.findByTestId('analysis-detail-1')).findByRole('button', { name: 'Expand' })

    fireEvent.click(expand)
    let dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Search files' }), { target: { value: 'manual' } })
    fireEvent.click(within(dialog).getByTestId('analysis-show-totals'))
    expect(within(dialog).getByTestId('analysis-show-totals')).toHaveAttribute('aria-pressed', 'false')

    fireEvent.keyDown(dialog, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    fireEvent.click(expand)
    dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('textbox', { name: 'Search files' })).toHaveValue('')
    expect(within(dialog).getByTestId('analysis-show-totals')).toHaveAttribute('aria-pressed', 'true')
  })
})

// A failed load must say so: "No analyses yet" for a server error reads as
// "the analyses are gone".
describe('ProjectAnalysesTab when loading fails', () => {
  it('the list shows the error with a Retry, not "No analyses yet"', async () => {
    vi.mocked(listAnalyses)
      .mockReset()
      .mockRejectedValueOnce(new Error('server unavailable'))
      .mockResolvedValueOnce([analysis(1, 'First run')])

    renderTab()

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent("Couldn't load the analyses: server unavailable")
    expect(screen.queryByText(/No analyses yet/)).not.toBeInTheDocument()
    fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    expect(await screen.findByTestId('analysis-row-1')).toBeInTheDocument()
  })

  it('opened details that fail to load show the error with a Retry', async () => {
    vi.mocked(getAnalysis)
      .mockReset()
      .mockRejectedValueOnce(new Error('timeout'))
      .mockImplementation(async id => ({ analysis: analysis(id, `Analysis ${id}`), breakdowns: [] }))

    renderTab()
    fireEvent.click(await screen.findByTestId('analysis-row-1'))

    const detail = await screen.findByTestId('analysis-detail-1')
    const alert = await within(detail).findByRole('alert')
    expect(alert).toHaveTextContent("Couldn't load the analysis: timeout")
    fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(within(detail).queryByRole('alert')).not.toBeInTheDocument())
  })
})

describe('ProjectAnalysesTab delete', () => {
  it('a refused delete tells the user and keeps the row', async () => {
    vi.mocked(deleteAnalysis).mockRejectedValueOnce(new Error('analysis is in use'))

    renderTab()
    fireEvent.click(within(await screen.findByTestId('analysis-row-1')).getByRole('button', { name: 'Delete First run' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete' }))

    await waitFor(() => expect(deleteAnalysis).toHaveBeenCalledWith(1))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('analysis is in use')))
    expect(screen.getByTestId('analysis-row-1')).toBeInTheDocument()
  })
})

describe('ProjectAnalysesTab weighted words', () => {
  // Undone in a hook, so a failing assertion cannot leave the mock on for later tests.
  let restoreViewport: (() => void) | undefined
  afterEach(() => { restoreViewport?.(); restoreViewport = undefined })

  it('an analysis run with weights offers Weighted words and shows them', async () => {
    vi.mocked(getAnalysis).mockImplementation(async id => ({
      analysis: { ...analysis(id, `Analysis ${id}`), analysis_bands: orgBands() },
      breakdowns: [analysisRow({ id: 1, target_language: 'de', job_name_snapshot: 'a.txt', new_words: 40, new_weighted_words: 37 })],
    }))
    renderTab()
    fireEvent.click(await screen.findByTestId('analysis-row-1'))
    const detail = await screen.findByTestId('analysis-detail-1')
    expect(within(detail).queryByTestId('analysis-weight-row')).toBeNull()
    fireEvent.click(await within(detail).findByRole('radio', { name: 'Weighted words' }))
    expect(within(detail).getAllByText('37').length).toBeGreaterThan(0)
    // A Weight row under the header names the weight each band used.
    expect(within(detail).getAllByTestId('analysis-weight-row')[0]).toHaveTextContent(/^Weight/)
    expect(within(detail).getAllByTestId('analysis-weight-new')[0]).toHaveTextContent(/^100%$/)
    expect(within(detail).getAllByTestId('analysis-weight-fuzzy_85')[0]).toHaveTextContent(/^50%$/)

    // The expanded view has the weighted words too, with each band's weight.
    restoreViewport = mockVirtualViewport(1200, 800)
    fireEvent.click(within(detail).getByRole('button', { name: 'Expand' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getAllByRole('columnheader', { name: 'Weighted words' })).toHaveLength(7)
    expect(within(dialog).getByTestId('analysis-full-weight-new')).toHaveTextContent(/^100%$/)
  })

  it('an analysis run before weights applied has no Weighted words', async () => {
    renderTab()
    fireEvent.click(await screen.findByTestId('analysis-row-1'))
    const detail = await screen.findByTestId('analysis-detail-1')
    await within(detail).findByRole('radio', { name: 'Words' })
    expect(within(detail).queryByRole('radio', { name: 'Weighted words' })).toBeNull()
  })
})
