import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider, focusManager } from '@tanstack/react-query'
import { getDocumentPreview, type DocumentPreview } from '@/api/editor'
import { ApiError } from '@/api/request'
import { TooltipProvider } from '@/components/ui/tooltip'
import { queryKeys } from '@/lib/query-keys'
import { DocumentPreviewPane } from './DocumentPreviewPane'

const marks = vi.hoisted(() => ({ failNext: false }))
vi.mock('@/lib/preview-marks', async importOriginal => {
  const real = await importOriginal<typeof import('@/lib/preview-marks')>()
  return {
    ...real,
    resolvePreviewMarks: (doc: Document) => {
      if (marks.failNext) {
        marks.failNext = false
        throw new Error('render failed')
      }
      return real.resolvePreviewMarks(doc)
    },
  }
})

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

vi.mock('@/api/editor', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api/editor')>()),
  getDocumentPreview: vi.fn(),
}))

function renderPane(doc: DocumentPreview) {
  vi.mocked(getDocumentPreview).mockResolvedValue(doc)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <DocumentPreviewPane
          jobId={1}
          format="html"
          activeSegmentId={null}
          draftText=""
          sourceText=""
          saved={new Map()}
          onSelectSegment={() => {}}
          onClose={() => {}}
        />
      </TooltipProvider>
    </QueryClientProvider>,
  )
  return { ...view, qc }
}

describe('DocumentPreviewPane', () => {
  beforeEach(() => { vi.mocked(getDocumentPreview).mockReset() })

  it('says why a preview is unavailable when the server gives a reason', async () => {
    renderPane({ kind: 'unavailable', reason: 'The original file is not in storage, so it cannot be shown.' })
    expect(await screen.findByText('The original file is not in storage, so it cannot be shown.')).toBeInTheDocument()
    expect(screen.queryByTitle('Document preview')).toBeNull()
  })

  it('names the file type when that is the reason', async () => {
    renderPane({ kind: 'unavailable' })
    expect(await screen.findByText('Preview is not supported for this file type.')).toBeInTheDocument()
  })

  it('says a file type has no preview without asking the server', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <DocumentPreviewPane jobId={1} format="xml" activeSegmentId={null} draftText="" sourceText="" saved={new Map()} onSelectSegment={() => {}} onClose={() => {}} />
        </TooltipProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByText('Preview is not supported for this file type.')).toBeInTheDocument()
    expect(screen.queryByTestId('preview-side')).toBeNull()
    expect(getDocumentPreview).not.toHaveBeenCalled()
  })

  it('shows the document in a frame that runs no script', async () => {
    renderPane({ kind: 'html', html: '<p>Hello</p>' })
    const frame = await screen.findByTitle('Document preview')
    expect(frame.getAttribute('sandbox')).toBe('allow-same-origin')
    expect(frame.getAttribute('srcdoc')).toContain('<p>Hello</p>')
  })

  it('renders the file again after a bulk change to the job\'s translations', async () => {
    // Apply TM, Replace all and the like invalidate the job's translations;
    // nothing is saved here, so only that invalidation can bring the new text.
    const { qc } = renderPane({ kind: 'html', html: '<p>Hello</p>' })
    expect((await screen.findByTitle('Document preview')).getAttribute('srcdoc')).toContain('<p>Hello</p>')
    vi.mocked(getDocumentPreview).mockResolvedValue({ kind: 'html', html: '<p>Bonjour</p>' })
    await act(() => qc.invalidateQueries({ queryKey: queryKeys.job.translations(1) }))
    await waitFor(() => expect(screen.getByTitle('Document preview').getAttribute('srcdoc')).toContain('<p>Bonjour</p>'))
  })

  it('renders the file again when the user comes back to the editor', async () => {
    renderPane({ kind: 'html', html: '<p>Hello</p>' })
    await screen.findByTitle('Document preview')
    expect(getDocumentPreview).toHaveBeenCalledTimes(1)
    act(() => { focusManager.setFocused(false) })
    act(() => { focusManager.setFocused(true) })
    await waitFor(() => expect(getDocumentPreview).toHaveBeenCalledTimes(2))
    focusManager.setFocused(undefined)
  })

  it('loads the frame again when a Word file renders again', async () => {
    renderPane({ kind: 'docx', docx: '' })
    const frame = await screen.findByTitle('Document preview')
    const first = frame.getAttribute('srcdoc')
    await new Promise(r => setTimeout(r, 5))
    act(() => { focusManager.setFocused(false) })
    act(() => { focusManager.setFocused(true) })
    await waitFor(() => expect(getDocumentPreview).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(screen.getByTitle('Document preview').getAttribute('srcdoc')).not.toBe(first))
    focusManager.setFocused(undefined)
  })

  it('has no refresh button: it renders again by itself', async () => {
    renderPane({ kind: 'html', html: '<p>Hello</p>' })
    await screen.findByTitle('Document preview')
    expect(screen.queryByRole('button', { name: /refresh/i })).toBeNull()
  })

  it('has no close button in the separate window, which closes itself', async () => {
    vi.mocked(getDocumentPreview).mockResolvedValue({ kind: 'html', html: '<p>Hello</p>' })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <DocumentPreviewPane jobId={1} format="html" activeSegmentId={null} draftText="" sourceText="" saved={new Map()} onSelectSegment={() => {}} />
        </TooltipProvider>
      </QueryClientProvider>,
    )
    await screen.findByTitle('Document preview')
    expect(screen.queryByRole('button', { name: 'Close preview' })).toBeNull()
  })

  it('has a close button in the pane under the grid', async () => {
    renderPane({ kind: 'html', html: '<p>Hello</p>' })
    expect(await screen.findByRole('button', { name: 'Close preview' })).toBeInTheDocument()
  })

  it('shows the document again after Retry when rendering it in the frame failed', async () => {
    marks.failNext = true
    renderPane({ kind: 'html', html: '<p>Hello</p>' })
    const retry = await screen.findByRole('button', { name: 'Retry' })
    await userEvent.click(retry)
    expect(await screen.findByTitle('Document preview')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull()
  })

  it('shows the sheet picked in the sheet picker', async () => {
    vi.mocked(getDocumentPreview)
      .mockResolvedValueOnce({ kind: 'html', html: '<p>First sheet</p>', sheets: ['Prices', 'Notes'], sheet: 'Prices' })
      .mockResolvedValueOnce({ kind: 'html', html: '<p>Second sheet</p>', sheets: ['Prices', 'Notes'], sheet: 'Notes' })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <DocumentPreviewPane jobId={1} format="html" activeSegmentId={null} draftText="" sourceText="" saved={new Map()} onSelectSegment={() => {}} />
        </TooltipProvider>
      </QueryClientProvider>,
    )
    const picker = await screen.findByTestId('preview-sheet')
    await userEvent.selectOptions(picker, 'Notes')
    await waitFor(() => expect(getDocumentPreview).toHaveBeenLastCalledWith(1, 'target', 'Notes', expect.anything()))
    await waitFor(() => expect(screen.getByTitle('Document preview').getAttribute('srcdoc')).toContain('Second sheet'))
  })

  it('never asks the server for a file type without a preview, not even after a save', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      const pane = (saved: ReadonlyMap<number, string>) => (
        <QueryClientProvider client={qc}>
          <TooltipProvider>
            <DocumentPreviewPane jobId={1} format="xml" activeSegmentId={null} draftText="" sourceText="" saved={saved} onSelectSegment={() => {}} onClose={() => {}} />
          </TooltipProvider>
        </QueryClientProvider>
      )
      const { rerender } = render(pane(new Map([[5, 'Old']])))
      await screen.findByText('Preview is not supported for this file type.')
      rerender(pane(new Map([[5, 'New']])))
      await act(async () => { vi.advanceTimersByTime(3000) })
      expect(getDocumentPreview).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
    }
  })

  it('asks the server while the file type is not known yet, and shows its error', async () => {
    vi.mocked(getDocumentPreview).mockRejectedValue(new Error('Not found'))
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <DocumentPreviewPane jobId={1} format={undefined} activeSegmentId={null} draftText="" sourceText="" saved={new Map()} onSelectSegment={() => {}} />
        </TooltipProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeInTheDocument()
  })

  it('does not render a file with no preview again on saves or on focus', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      vi.mocked(getDocumentPreview).mockResolvedValue({ kind: 'unavailable', reason: 'This file is too large to preview.' })
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      const pane = (saved: ReadonlyMap<number, string>) => (
        <QueryClientProvider client={qc}>
          <TooltipProvider>
            <DocumentPreviewPane jobId={1} format="html" activeSegmentId={null} draftText="" sourceText="" saved={saved} onSelectSegment={() => {}} onClose={() => {}} />
          </TooltipProvider>
        </QueryClientProvider>
      )
      const { rerender } = render(pane(new Map([[5, 'Old']])))
      await screen.findByText('This file is too large to preview.')
      rerender(pane(new Map([[5, 'New']])))
      act(() => { focusManager.setFocused(false) })
      act(() => { focusManager.setFocused(true) })
      await act(async () => { vi.advanceTimersByTime(3000) })
      expect(getDocumentPreview).toHaveBeenCalledTimes(1)
    } finally {
      focusManager.setFocused(undefined)
      vi.useRealTimers()
    }
  })
  it('offers Retry when the server is busy before anything is shown', async () => {
    vi.mocked(getDocumentPreview).mockRejectedValue(new ApiError(503, 'Too many large files are being read right now. Try again in a moment.'))
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <TooltipProvider>
          <DocumentPreviewPane jobId={1} format="pptx" activeSegmentId={null} draftText="" sourceText="" saved={new Map()} onSelectSegment={() => {}} onClose={() => {}} />
        </TooltipProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(screen.queryByTestId('preview-busy')).toBeNull()
  })

  it('keeps the document on screen while the server is busy, and shows the new one once it answers', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const { qc } = renderPane({ kind: 'html', html: '<p>Hello</p>' })
      expect((await screen.findByTitle('Document preview')).getAttribute('srcdoc')).toContain('<p>Hello</p>')
      vi.mocked(getDocumentPreview).mockRejectedValue(new ApiError(503, 'Too many large files are being read right now. Try again in a moment.'))
      await act(() => qc.invalidateQueries({ queryKey: queryKeys.job.translations(1) }))
      expect(await screen.findByTestId('preview-busy')).toHaveTextContent('The server is busy')
      expect(screen.getByTitle('Document preview').getAttribute('srcdoc')).toContain('<p>Hello</p>')
      expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull()

      vi.mocked(getDocumentPreview).mockResolvedValue({ kind: 'html', html: '<p>Bonjour</p>' })
      // It asks the busy server again after 10 s, not before: still the first
      // load and the refetch the server turned away.
      await act(async () => { vi.advanceTimersByTime(9_000) })
      expect(getDocumentPreview).toHaveBeenCalledTimes(2)
      expect(screen.getByTitle('Document preview').getAttribute('srcdoc')).toContain('<p>Hello</p>')
      expect(screen.getByTestId('preview-busy')).toBeInTheDocument()
      await act(async () => { vi.advanceTimersByTime(1_500) })
      await waitFor(() => expect(screen.getByTitle('Document preview').getAttribute('srcdoc')).toContain('<p>Bonjour</p>'))
      expect(screen.queryByTestId('preview-busy')).toBeNull()
    } finally {
      vi.useRealTimers()
    }
  })
})
