import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, act } from '@testing-library/react'
import { toast } from 'sonner'
import type { EditorRow } from '@/api/editor'
import { useDocumentPreviewPanel, MIN_GRID_HEIGHT, type DocumentPreviewPanelOptions } from './useDocumentPreviewPanel'

vi.mock('sonner', () => ({ toast: Object.assign(vi.fn(), { error: vi.fn() }) }))

beforeEach(() => {
  localStorage.clear()
  vi.mocked(toast).mockClear()
  vi.mocked(toast.error).mockClear()
})

function setup(opts: Partial<DocumentPreviewPanelOptions> = {}) {
  const base: DocumentPreviewPanelOptions = {
    projectId: 2,
    jobId: 9,
    format: 'docx',
    activeSegmentId: null,
    draftText: '',
    sourceText: '',
    rows: new Map(),
    indexOf: id => (id === 50 ? 5 : undefined),
    scrollToRow: vi.fn(async () => true),
    filteredIndices: [0, 1, 2, 3, 4, 5],
    clearFilters: vi.fn(),
    ...opts,
  }
  const hook = renderHook((p: DocumentPreviewPanelOptions) => useDocumentPreviewPanel(p), { initialProps: base })
  return { ...hook, base }
}

describe('useDocumentPreviewPanel', () => {
  it("gives the preview the open segment's source with its tags, so an entity tag reads as its character", () => {
    const rich = 'quality<x id="1" ctype="x-pattern" original_markup="&amp;nbsp;"/>guide'
    const row = (source_rich_text: string | null) => ({ segment: { source_rich_text } }) as unknown as EditorRow
    const tagged = setup({ activeSegmentId: 7, sourceText: 'qualityguide', rows: new Map([[7, row(rich)]]) })
    expect(tagged.result.current.sourceText).toBe(rich)
    const plain = setup({ activeSegmentId: 7, sourceText: 'Plain text', rows: new Map([[7, row(null)]]) })
    expect(plain.result.current.sourceText).toBe('Plain text')
  })

  it('opens for every format, says which have a preview, and remembers it per browser', () => {
    const { result } = setup()
    expect(result.current.supported).toBe(true)
    act(() => result.current.openByClick())
    expect(result.current.open).toBe(true)
    expect(localStorage.getItem('cat-preview-open')).toBe('true')

    // A format without a preview still opens: the pane says it is not supported.
    const json = setup({ format: 'json_i18n' })
    expect(json.result.current.available).toBe(true)
    expect(json.result.current.supported).toBe(false)
    expect(json.result.current.open).toBe(true)

    const loading = setup({ format: undefined })
    expect(loading.result.current.available).toBe(false)
    expect(loading.result.current.open).toBe(false)
  })

  it('opens the clicked segment', async () => {
    const { result, base } = setup()
    await act(() => result.current.selectSegment(50))
    expect(base.scrollToRow).toHaveBeenCalledWith(5, { instant: true })
    expect(toast).not.toHaveBeenCalled()
  })

  it('offers to clear a filter that hides the segment, then opens it', async () => {
    let calls = 0
    // Hidden at first; shown once the filter is cleared.
    const scrollToRow = vi.fn(async (i: number) => i !== 5 || calls++ > 0)
    const { result, base, rerender } = setup({ scrollToRow, filteredIndices: [0, 1] })
    await act(() => result.current.selectSegment(50))
    expect(toast).toHaveBeenCalledTimes(1)
    const action = vi.mocked(toast).mock.calls[0][1]!.action as { onClick: (e: unknown) => void }
    act(() => action.onClick(undefined))
    expect(base.clearFilters).toHaveBeenCalled()
    rerender({ ...base, scrollToRow, filteredIndices: [0, 1, 2, 3, 4, 5] })
    expect(scrollToRow).toHaveBeenLastCalledWith(5, { instant: true })
    expect(scrollToRow).toHaveBeenCalledTimes(2)
  })

  it('pops the preview out into a window named for the job and closes the pane', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    const { result } = setup()
    act(() => result.current.openByClick())
    await act(() => result.current.popOut())
    expect(open).toHaveBeenCalledWith('/projects/2/jobs/9/preview', 'openloc-preview-9', expect.stringContaining('popup'))
    expect(result.current.open).toBe(false)
    open.mockRestore()
  })

  it('keeps the pane and says so when the browser blocks the window', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const { result } = setup()
    act(() => result.current.openByClick())
    await act(() => result.current.popOut())
    expect(result.current.open).toBe(true)
    expect(toast.error).toHaveBeenCalled()
    open.mockRestore()
  })

  it('shares the text of the loaded rows', () => {
    const rows = new Map([
      [1, { translation: { active_text: 'Plain', active_rich_text: '' } }],
      [2, { translation: { active_text: 'Bold', active_rich_text: '<g id="1">Bold</g>' } }],
      [3, { translation: null }],
    ]) as unknown as DocumentPreviewPanelOptions['rows']
    const { result } = setup({ rows })
    // An untranslated row is there too, with no text: its first save is a change.
    expect([...result.current.saved]).toEqual([[1, 'Plain'], [2, '<g id="1">Bold</g>'], [3, '']])
  })

  it('in the multi-file editor, gives each file only its own rows', () => {
    const rows = new Map([
      [1, { translation: { active_text: 'In A', active_rich_text: '' } }],
      [2, { translation: { active_text: 'In B', active_rich_text: '' } }],
    ]) as unknown as DocumentPreviewPanelOptions['rows']
    const jobOfSegment = (id: number) => (id === 1 ? 9 : 10)
    const { result, rerender, base } = setup({ rows, jobIds: [9, 10], jobOfSegment })
    expect([...result.current.saved]).toEqual([[1, 'In A']])
    rerender({ ...base, rows, jobIds: [9, 10], jobOfSegment, jobId: 10 })
    expect([...result.current.saved]).toEqual([[2, 'In B']])
  })

  it('opens when the closed tab is dragged up, at the dragged height, and the click after the drag keeps it', () => {
    const { result } = setup()
    expect(result.current.open).toBe(false)
    act(() => result.current.resize.reopenDragProps.onPointerDown({ clientX: 0, clientY: 700 } as React.PointerEvent))
    act(() => { window.dispatchEvent(new MouseEvent('pointermove', { clientX: 0, clientY: 450 })) })
    expect(result.current.open).toBe(true)
    expect(result.current.resize.width).toBe(250)
    act(() => { window.dispatchEvent(new MouseEvent('pointerup', { clientX: 0, clientY: 450 })) })
    act(() => result.current.openByClick())
    expect(result.current.open).toBe(true)
    expect(localStorage.getItem('cat-preview-height')).toBe('250')
  })

  it('keeps room for the segment list in a short column, and gives the saved height back in a tall one', () => {
    localStorage.setItem('cat-preview-height', '669')
    const { result, rerender, base } = setup({ columnHeight: 500 })
    expect(result.current.resize.width).toBe(500 - MIN_GRID_HEIGHT)

    rerender({ ...base, columnHeight: 1400 })
    expect(result.current.resize.width).toBe(669)

    // Too short for both: the pane keeps its own minimum.
    rerender({ ...base, columnHeight: 150 })
    expect(result.current.resize.width).toBe(80)
    expect(localStorage.getItem('cat-preview-height')).toBe('669')
  })
})
