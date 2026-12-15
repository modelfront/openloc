import { describe, expect, it, vi, beforeEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import type { IndexRow } from '../lib/editor-index'
import type { EditorIndex } from '../api'
import { refetchIndexWithPages, useEditorEdits, useEditorPages, useEditorSortedPages } from './useEditorRows'

const getEditorRows = vi.fn()
const getEditorIndex = vi.fn()
const getEditorEdits = vi.fn()
vi.mock('../api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../api')>()),
  getEditorEdits: (...args: unknown[]) => getEditorEdits(...args),
  getEditorRows: (...args: unknown[]) => getEditorRows(...args),
  getEditorIndex: (...args: unknown[]) => getEditorIndex(...args),
}))

/** A fresh query client, without retries, to render a hook in. */
function clientWrapper() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  return { qc, wrapper }
}

const rowsOf = (ids: number[]) => ids.map(id => ({ segmentId: id }) as IndexRow)

beforeEach(() => {
  getEditorRows.mockReset().mockImplementation(async (_job: number, ids: number[]) =>
    ids.map(id => ({ segment: { id }, translation: null })))
})

describe('useEditorPages', () => {
  // A split replaces a row with two new ones and leaves the page's first row
  // where it was: the page is fetched again with the new ids, or the new rows
  // never load.
  it('fetches a page again when its segments change behind the same first row', async () => {
    const { wrapper } = clientWrapper()
    const { result, rerender } = renderHook(({ rows }) => useEditorPages(7, rows, [0, 1, 2, 3]), {
      wrapper, initialProps: { rows: rowsOf([1, 2, 3]) },
    })
    await waitFor(() => expect(result.current.has(2)).toBe(true))

    rerender({ rows: rowsOf([1, 21, 22, 3]) })
    await waitFor(() => expect(result.current.has(21) && result.current.has(22)).toBe(true))
    expect(getEditorRows).toHaveBeenLastCalledWith(7, [1, 21, 22, 3])
  })
})

describe('useEditorEdits', () => {
  // The Edited filter compares epoch milliseconds: the server's timestamps
  // arrive as text and are read as instants, whatever the zone they carry.
  it('maps each segment to its editor and the instant of the edit', async () => {
    getEditorEdits.mockResolvedValue({
      segment_ids: [1, 2], user_ids: [7, 9],
      edited_at: ['2026-01-01T10:00:00Z', '2026-01-01T12:30:00+02:00'],
      editors: [{ id: 7, name: 'Ada' }, { id: 9, name: 'Grace' }],
    })
    const { wrapper } = clientWrapper()
    const { result } = renderHook(() => useEditorEdits(7, true), { wrapper })
    await waitFor(() => expect(result.current.data).toBeDefined())
    expect(result.current.data!.bySegment.get(1)).toEqual({ userId: 7, at: 1767261600000 })
    expect(result.current.data!.bySegment.get(2)).toEqual({ userId: 9, at: 1767263400000 })
  })
})

describe('useEditorSortedPages', () => {
  // A sorted screen shows rows from all over the file: it loads them as the
  // grid shows them, one request for the screen, not a document page per row.
  it('loads a screen of sorted rows in one page, in display order', async () => {
    const { wrapper } = clientWrapper()
    const ids = Array.from({ length: 500 }, (_, i) => i + 1)
    // Every tenth row first: each sits on its own document page.
    const order = [...ids.keys()].sort((a, b) => (a % 10) - (b % 10) || a - b)
    const { result } = renderHook(() => useEditorSortedPages(7, rowsOf(ids), order, [0, 1, 2, 3, 4, 5, 6, 7, 8, 9]), { wrapper })
    await waitFor(() => expect(result.current.has(91)).toBe(true))
    expect(getEditorRows).toHaveBeenCalledTimes(1)
    expect(getEditorRows).toHaveBeenCalledWith(7, order.slice(0, 50).map(i => i + 1))
  })

  it('loads nothing without an order', () => {
    const { wrapper } = clientWrapper()
    renderHook(() => useEditorSortedPages(7, rowsOf([1, 2]), null, [0, 1]), { wrapper })
    expect(getEditorRows).not.toHaveBeenCalled()
  })
})

/** An editor index of these segments, one row each, in this order. */
function indexOf(ids: number[]): EditorIndex {
  const fill = <T,>(v: T) => ids.map(() => v)
  return {
    segment_ids: ids, translation_ids: ids, positions: ids.map((_, i) => i), sub_positions: fill(0),
    joins_next: fill(false), joins_next_paragraph: fill(false), word_counts: fill(1), statuses: fill('needs_review'), has_target: fill(false),
    step_edited: fill(false), predicted: fill(false), origins: fill(''), tm_match: fill(null), locked: fill(false),
    in_flight: fill(''), confirmed_via: fill(''), qe_note_heads: fill(''), has_notes: fill(false), repetition: fill(0), source_ranks: fill(0), source_lengths: fill(0), target_ranks: fill(0),
  } as unknown as EditorIndex
}

describe('refetchIndexWithPages', () => {
  // A split joined straight back gives a page its old segment ids again, whose
  // cached copy is still fresh from before the split: the page is fetched
  // anew, or the editor shows the row as it was before the split.
  it('fetches the pages on screen even when their key is cached and fresh', async () => {
    const { qc, wrapper } = clientWrapper()
    const { result } = renderHook(() => useEditorPages(7, rowsOf([1, 2]), [0, 1]), { wrapper })
    await waitFor(() => expect(result.current.has(2)).toBe(true))
    expect(getEditorRows).toHaveBeenCalledTimes(1)

    getEditorIndex.mockResolvedValue(indexOf([1, 2]))
    await refetchIndexWithPages(qc, 7)
    expect(getEditorRows).toHaveBeenCalledTimes(2)
  })

  // A sorted grid's page on screen beside a document page has no page number:
  // the refresh still fetches the page after the last document page, which a
  // split pushes rows into.
  it('fetches the page after the last document page while a sorted page is on screen', async () => {
    const { qc, wrapper } = clientWrapper()
    const ids = Array.from({ length: 60 }, (_, i) => i + 1)
    const { result } = renderHook(() => ({
      doc: useEditorPages(7, rowsOf(ids), [0]),
      sorted: useEditorSortedPages(7, rowsOf(ids), [...ids.keys()].reverse(), [0]),
    }), { wrapper })
    await waitFor(() => expect(result.current.doc.has(1) && result.current.sorted.has(60)).toBe(true))

    getEditorIndex.mockResolvedValue(indexOf(ids))
    getEditorRows.mockClear()
    await refetchIndexWithPages(qc, 7)
    expect(getEditorRows).toHaveBeenCalledWith(7, ids.slice(50))
  })

  // A page that fails to load fails the whole refresh, so the caller falls
  // back to invalidating the editor's rows instead of trusting the cache.
  it('rejects when a page on screen fails to load', async () => {
    const { qc, wrapper } = clientWrapper()
    const { result } = renderHook(() => useEditorPages(7, rowsOf([1, 2]), [0, 1]), { wrapper })
    await waitFor(() => expect(result.current.has(2)).toBe(true))

    getEditorIndex.mockResolvedValue(indexOf([1, 2]))
    getEditorRows.mockRejectedValueOnce(new Error('page failed'))
    await expect(refetchIndexWithPages(qc, 7)).rejects.toThrow('page failed')
  })
})
